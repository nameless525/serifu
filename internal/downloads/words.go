package downloads

import (
	"fmt"
	"math"
)

// Rate says how fast a download is, the way people read it: "24 MB/s".
func Rate(perSecond float64) string {
	switch {
	case !(perSecond >= 1) || math.IsInf(perSecond, 0):
		return ""
	case perSecond >= 9.95e6:
		return fmt.Sprintf("%.0f MB/s", perSecond/1e6)
	case perSecond >= 1e6:
		return fmt.Sprintf("%.1f MB/s", perSecond/1e6)
	}
	return fmt.Sprintf("%.0f KB/s", math.Ceil(perSecond/1e3))
}

// Left says how long something still takes: "40 s", "3 min", "1 h 5 min".
func Left(seconds float64) string {
	switch {
	case !(seconds >= 0) || seconds > 100*3600:
		return ""
	case seconds < 59.5:
		return fmt.Sprintf("%d s", max(1, int(math.Round(seconds))))
	case seconds < 3570:
		return fmt.Sprintf("%d min", int(math.Round(seconds/60)))
	}
	m := int(math.Round(seconds / 60))
	if m%60 == 0 {
		return fmt.Sprintf("%d h", m/60)
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}
