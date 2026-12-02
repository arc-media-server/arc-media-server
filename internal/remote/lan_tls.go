package remote

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ams/internal/auth"
)

const lanTLSDomain = ".arc-lan.invalid"

// LANIdentity is a private TLS identity shared with devices by an authenticated pairing claim.
type LANIdentity struct {
	Pin    string
	config *tls.Config
}

func LoadLANIdentity(dataDir string) (*LANIdentity, error) {
	path := filepath.Join(dataDir, "lan-tls.pem")
	payload, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		payload, err = newLANIdentity()
		if err != nil {
			return nil, err
		}
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return nil, err
		}
		_, writeErr := file.Write(payload)
		if err := errors.Join(writeErr, file.Close()); err != nil {
			_ = os.Remove(path)
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	cert, err := tls.X509KeyPair(payload, payload)
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return nil, err
	}
	pin := sha256.Sum256(leaf.RawSubjectPublicKeyInfo)
	return &LANIdentity{Pin: hex.EncodeToString(pin[:]), config: &tls.Config{
		MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}, Certificates: []tls.Certificate{cert},
	}}, nil
}

func newLANIdentity() ([]byte, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return nil, err
	}
	now := time.Now()
	leaf := &x509.Certificate{
		SerialNumber: serial,
		DNSNames:     []string{"*" + lanTLSDomain},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.AddDate(5, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	return append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})...), nil
}

// TLSConfig keeps the normal HTTPS configuration and adds pinned HTTPS on the same socket.
// Only local clients and the dedicated LAN name can select the pinned identity.
func (l *LANIdentity) TLSConfig(public *tls.Config) *tls.Config {
	if l == nil {
		return public
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if public != nil {
		cfg = public.Clone()
	}
	cfg.GetConfigForClient = func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		if strings.HasSuffix(hello.ServerName, lanTLSDomain) {
			host, _, err := net.SplitHostPort(hello.Conn.RemoteAddr().String())
			if err != nil || !auth.IsHomeIP(host) {
				return nil, errors.New("direct LAN HTTPS is only available on the home network")
			}
			return l.config, nil
		}
		if public == nil {
			return nil, errors.New("public HTTPS is disabled")
		}
		if public.GetConfigForClient != nil {
			return public.GetConfigForClient(hello)
		}
		return nil, nil
	}
	return cfg
}
