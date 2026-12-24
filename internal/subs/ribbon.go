package subs

import (
	"math"
	"slices"
	"unicode/utf8"

	"serifu/internal/model"
)

const Buckets = 480

// Ribbon measures how much is said in each 1/480th of the episode, in characters a second, scaled
// so that the 95th percentile of the speaking buckets is 9.
func Ribbon(cues []model.Cue, length float64) model.Ribbon {
	if n := len(cues); n > 0 {
		length = max(length, cues[n-1].E)
	}
	r := model.Ribbon{Len: math.Round(length*100) / 100}
	var v [Buckets]float64
	if length > 0 {
		w := length / Buckets
		for _, c := range cues {
			rate := float64(utf8.RuneCountInString(c.T)) / max(c.E-c.S, 0.2)
			for i := int(c.S / w); i < Buckets && float64(i)*w < c.E; i++ {
				from, to := max(c.S, float64(i)*w), min(c.E, float64(i+1)*w)
				v[i] += rate * max(0, to-from) / w
			}
		}
	}
	var spoken []float64
	for _, x := range v {
		if x > 0 {
			spoken = append(spoken, x)
		}
	}
	bars := make([]byte, Buckets)
	top := 1.0
	if len(spoken) > 0 {
		slices.Sort(spoken)
		top = spoken[(len(spoken)-1)*95/100]
	}
	for i, x := range v {
		n := math.Round(x / top * 9)
		if x > 0 {
			n = min(max(n, 1), 9)
		}
		bars[i] = '0' + byte(n)
	}
	r.Bars = string(bars)
	return r
}

// LineAt is the last line that had begun by pos.
func LineAt(cues []model.Cue, pos float64) string {
	i, _ := slices.BinarySearchFunc(cues, pos, func(c model.Cue, p float64) int {
		if c.S <= p {
			return -1
		}
		return 1
	})
	if i == 0 {
		return ""
	}
	return cues[i-1].T
}
