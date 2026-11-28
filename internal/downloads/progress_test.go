package downloads

import (
	"strings"
	"sync/atomic"
	"testing"
)

func TestEncoderProgressUsesMediaTime(t *testing.T) {
	var percent atomic.Int64
	for _, test := range []struct {
		output string
		want   int64
	}{
		{"frame=200\nout_time_us=N/A\nout_time_us=-1000\nprogress=continue\n", 0},
		{"out_time_us=2500000\nprogress=continue\n", 25},
		{"out_time_us=2000000\nprogress=continue\n", 25},
		{"out_time_us=7999000\nprogress=continue\n", 79},
		{"out_time_us=10030000\nprogress=end\n", 99},
	} {
		if err := readProgress(strings.NewReader(test.output), 10_000, &percent); err != nil {
			t.Fatal(err)
		}
		if got := percent.Load(); got != test.want {
			t.Fatalf("progress %d, want %d after %q", got, test.want, test.output)
		}
	}
}
