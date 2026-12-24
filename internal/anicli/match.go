package anicli

import (
	"regexp"
	"strconv"
	"strings"

	"serifu/internal/text"
)

// want is what the bridge needs to choose for us. The driver writes it, the bridge reads it.
type want struct {
	Names   []string `json:"names"`
	Learned string   `json:"learned,omitempty"` // the title that was right last time
	Nth     int      `json:"nth,omitempty"`     // and which one, when several share that title
	Skip    []string `json:"skip,omitempty"`    // menu lines already found to be another show
	Ep      string   `json:"ep"`
}

const (
	sure      = 2.0  // an exact title, or one that was right before
	plausible = 0.45 // below this a candidate is not worth a run
)

// choose picks a line from ani-cli's "N title" menu. score is at least sure for an exact match.
func choose(lines []string, w want) (line string, score float64) {
	names := make([]string, 0, len(w.Names))
	for _, n := range w.Names {
		if n = text.Norm(n); n != "" {
			names = append(names, n)
		}
	}
	seen := 0
	for _, l := range lines {
		_, title, ok := strings.Cut(l, " ")
		if !ok {
			continue
		}
		s := 0.0
		if w.Learned != "" && title == w.Learned {
			if seen == w.Nth {
				s = sure * 2
			}
			seen++
		}
		s = max(s, rate(text.Norm(title), names))
		for _, k := range w.Skip {
			if k == l {
				s = 0
			}
		}
		if s > score {
			line, score = l, s
		}
	}
	return line, score
}

// rate compares a menu title with every known name. Earlier names win ties between exact matches.
func rate(title string, names []string) float64 {
	best := 0.0
	n := season(title)
	for i, k := range names {
		s := text.Similar(title, k)
		switch {
		case title == k:
			s = sure + 1/float64(i+2)
		case n != season(k):
			s *= 0.6 // the right show but the wrong season is the easiest mistake to make
		}
		best = max(best, s)
	}
	return best
}

var (
	seasonRe = regexp.MustCompile(`\b(?:season|part|cour) (\d{1,2})\b|\b(\d{1,2})(?:st|nd|rd|th) (?:season|part|cour)\b| (\d{1,2})$| (ii|iii|iv|v|vi)$`)
	roman    = map[string]int{"ii": 2, "iii": 3, "iv": 4, "v": 5, "vi": 6}
)

// season reads the season number out of a normalised title; 1 when it does not say.
func season(t string) int {
	m := seasonRe.FindStringSubmatch(t)
	if m == nil {
		return 1
	}
	for _, g := range m[1:4] {
		if g != "" {
			n, _ := strconv.Atoi(g)
			return n
		}
	}
	return roman[m[4]]
}

// nth says how many lines before this one carry the same title.
func nth(lines []string, line string) int {
	_, title, _ := strings.Cut(line, " ")
	n := 0
	for _, l := range lines {
		if l == line {
			break
		}
		if _, t, _ := strings.Cut(l, " "); t == title {
			n++
		}
	}
	return n
}
