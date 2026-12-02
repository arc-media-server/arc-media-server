package remote

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestLANIdentitySharesHTTPListenerAndPersistsAcrossStarts(t *testing.T) {
	dir := t.TempDir()
	identity, err := LoadLANIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, err := LoadLANIdentity(dir)
	if err != nil || again.Pin != identity.Pin {
		t.Fatalf("LAN identity changed across reload: %v", err)
	}
	stat, err := os.Stat(filepath.Join(dir, "lan-tls.pem"))
	if err != nil || (runtime.GOOS != "windows" && stat.Mode().Perm()&0077 != 0) {
		t.Fatalf("LAN key permissions: %v (%v)", stat, err)
	}

	raw, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil {
			_, _ = io.WriteString(w, "pinned LAN")
		} else {
			_, _ = io.WriteString(w, "plain HTTP")
		}
	})}
	listener := Listener(raw, func() *tls.Config { return identity.TLSConfig(nil) })
	t.Cleanup(func() { _ = srv.Close(); _ = listener.Close() })
	go func() { _ = srv.Serve(listener) }()

	r, err := http.Get("http://" + listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(r.Body)
	r.Body.Close()
	if err != nil || string(body) != "plain HTTP" {
		t.Fatalf("existing HTTP changed: %q (%v)", body, err)
	}
	leaf, err := x509.ParseCertificate(identity.config.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	const host = "127-0-0-1-pilot.arc-lan.invalid"
	tlsConfig := &tls.Config{ServerName: host, RootCAs: roots, MinVersion: tls.VersionTLS12}
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp4", listener.Addr().String())
		},
		TLSClientConfig: tlsConfig,
	}}
	defer client.CloseIdleConnections()
	response, err := client.Get("https://" + host + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err = io.ReadAll(response.Body)
	actual := sha256.Sum256(response.TLS.PeerCertificates[0].RawSubjectPublicKeyInfo)
	if err != nil || string(body) != "pinned LAN" || hex.EncodeToString(actual[:]) != identity.Pin {
		t.Fatalf("direct HTTPS response: %q, %v", body, err)
	}
	if _, err := tls.Dial("tcp4", listener.Addr().String(), &tls.Config{ServerName: "arc.example.test", RootCAs: roots}); err == nil {
		t.Fatal("the private certificate was accepted on the public hostname")
	}
	if _, err := tls.Dial("tcp4", listener.Addr().String(), &tls.Config{ServerName: host}); err == nil {
		t.Fatal("the private certificate was trusted without the paired key")
	}
}
