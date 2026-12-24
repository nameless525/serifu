package downloads

import (
	"math"
	"testing"
)

func TestWords(t *testing.T) {
	for in, want := range map[float64]string{29.58e6: "30 MB/s", 3.36e6: "3.4 MB/s", 9.96e6: "10 MB/s", 512e3: "512 KB/s", 20: "1 KB/s", 0: "", math.Inf(1): ""} {
		if got := Rate(in); got != want {
			t.Errorf("Rate(%v) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[float64]string{0: "1 s", 5: "5 s", 59.6: "1 min", 62: "1 min", 90: "2 min", 3569: "59 min", 3580: "1 h", 3900: "1 h 5 min", -1: "", 1e9: ""} {
		if got := Left(in); got != want {
			t.Errorf("Left(%v) = %q, want %q", in, got, want)
		}
	}
}
