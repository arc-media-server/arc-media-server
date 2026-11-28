package downloads

import (
	"context"
	"os"
	"testing"
	"time"

	"ams/internal/probe"
)

func TestConvertedDownloadReleaseCancelsPreparation(t *testing.T) {
	st, original, m, _ := fixture(t)
	// Match normal worker ownership. The conversion blocks during source inspection until release.
	source, err := st.DownloadSource(t.Context(), original)
	if err != nil {
		t.Fatal(err)
	}
	d, _, err := st.CreateDownloadQuality(t.Context(), original.UserID, original.SessionHash, original.ItemID, "converted", *source, "480p")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	m.ConfigureBundles(root, "", nil, nil)
	started := make(chan struct{})
	m.ConfigureConversion(func() string { return "unused" }, func(ctx context.Context, _ string) (*probe.Result, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}, nil)
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- m.Prepare(ctx, d) }()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("preparation stopped before source inspection: %v", err)
	case <-ctx.Done():
		t.Fatal("preparation did not start")
	}
	if err = st.DeleteDownload(ctx, d.UserID, d.SessionHash, d.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("preparation did not stop after release")
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatalf("release left staged media: %v %v", entries, err)
	}
	data, err := os.ReadFile(d.SourcePath)
	if err != nil || string(data) != "generated fixture bytes" {
		t.Fatalf("source changed: %q %v", data, err)
	}
}
