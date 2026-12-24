package find

import (
	"runtime"
	"slices"
	"testing"
	"time"
)

func everyQuery(tb testing.TB) (*Index, []string) {
	x := catalogue(tb)
	m := newMistakes(x)
	var out []string
	for _, k := range []string{"exact", "one", "two", "half", "words", "ear", "seasons"} {
		for i, q := range m.make(k) {
			if i%5 == 0 {
				out = append(out, q.text)
			}
		}
	}
	m.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return x, out
}

func BenchmarkFind(b *testing.B) {
	x, qs := everyQuery(b)
	var took []time.Duration
	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		least := time.Hour // of three: other programs also want the processor
		for range 3 {
			at := time.Now()
			x.Find(Ask{Text: qs[i%len(qs)], Limit: 20})
			least = min(least, time.Since(at))
		}
		took = append(took, least)
	}
	slices.Sort(took)
	b.ReportMetric(float64(took[len(took)/2].Microseconds()), "µs/p50")
	b.ReportMetric(float64(took[len(took)*95/100].Microseconds()), "µs/p95")
	b.ReportMetric(float64(took[len(took)*99/100].Microseconds()), "µs/p99")
}

func BenchmarkOpen(b *testing.B) {
	if len(Titles) == 0 {
		b.Skip("built apart from the catalogue")
	}
	b.ReportAllocs()
	var x *Index
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for b.Loop() {
		x, _ = Open(Titles)
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	b.ReportMetric(float64(after.HeapAlloc-before.HeapAlloc)/(1<<20), "MB-kept")
	runtime.KeepAlive(x)
}
