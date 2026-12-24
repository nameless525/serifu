package demo

import (
	_ "embed"
	"math"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"serifu/internal/model"
)

//go:embed scenes.txt
var scenesText string

type scene struct {
	pace  float64 // how quickly people talk; 1 is relaxed
	lines []string
}

var scenes = func() []scene {
	var out []scene
	for line := range strings.Lines(scenesText) {
		line = strings.TrimSpace(line)
		switch {
		case line == "" || line[0] == '#':
		case strings.HasPrefix(line, "=="):
			f := strings.Fields(line)
			pace, _ := strconv.ParseFloat(f[2], 64)
			out = append(out, scene{pace: pace})
		default:
			s := &out[len(out)-1]
			s.lines = append(s.lines, line)
		}
	}
	return out
}()

const opening = 24.0 // seconds of opening after the cold open

// episode writes a whole episode's subtitles. The same title and episode always give the same
// ones, and no two have the same shape.
func episode(id int, ep string, length float64) (model.CueTrack, []model.Skip) {
	r := rand.New(rand.NewPCG(uint64(id), uint64(model.EpNum(ep)*10)))
	order := r.Perm(len(scenes))
	t := model.CueTrack{Source: "vtt", Cues: []model.Cue{}, Signs: []model.Cue{}}
	at := 3 + r.Float64()*5
	end := length - 46
	var skips []model.Skip
	round := func(x float64) float64 { return math.Round(x*100) / 100 }
	for n := 0; at < end; n++ {
		sc := scenes[order[n%len(order)]]
		for _, l := range sc.lines {
			if at >= end {
				break
			}
			if g, ok := strings.CutPrefix(l, "+ "); ok {
				gap, _ := strconv.ParseFloat(g, 64)
				at += gap * (0.5 + r.Float64()*0.6)
				continue
			}
			c := model.Cue{S: round(at)}
			if l[0] == '[' {
				c.T, c.Top = strings.Trim(l, "[]"), true
				c.E = round(at + 3.5)
				t.Signs = append(t.Signs, c)
				at += 1.5
				continue
			}
			if rest, ok := strings.CutPrefix(l, "~"); ok {
				l, c.I = strings.TrimSpace(rest), true
			}
			chars := float64(utf8.RuneCountInString(l))
			took := max(0.9, chars/(15*sc.pace)+0.35+r.Float64()*0.3)
			c.T, c.E = wrap(l), round(at+took)
			t.Cues = append(t.Cues, c)
			at += took + (0.1+r.Float64()*0.7)/sc.pace
		}
		at += 2 + r.Float64()*7
		if n == 0 { // the opening follows the first scene
			skips = append(skips, model.Skip{Kind: "op", S: round(at), E: round(at + opening)})
			for i, l := range []string{"♪ Carry the light as far as it goes ♪", "♪ and leave it for whoever comes next ♪"} {
				s := at + 5 + float64(i)*9
				t.Signs = append(t.Signs, model.Cue{S: round(s), E: round(s + 7), T: l, Top: true, I: true})
			}
			at += opening + 1 + r.Float64()*2
		}
	}
	slices.SortFunc(t.Signs, func(a, b model.Cue) int { return int(math.Copysign(1, a.S-b.S)) })
	skips = append(skips, model.Skip{Kind: "ed", S: round(length - 40), E: round(length - 4)})
	return t, skips
}

// wrap breaks a long line in two near the middle, as subtitles do.
func wrap(s string) string {
	if len(s) <= 42 {
		return s
	}
	best := -1
	for i, r := range s {
		if r == ' ' && (best < 0 || abs(i-len(s)/2) < abs(best-len(s)/2)) {
			best = i
		}
	}
	if best < 0 {
		return s
	}
	return s[:best] + "\n" + s[best+1:]
}

func abs(x int) int { return max(x, -x) }
