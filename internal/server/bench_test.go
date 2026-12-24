package server

import (
	"fmt"
	"testing"

	"serifu/internal/model"
	"serifu/internal/store"
)

// A library of 500 titles, half of them watched. The budget for a cached answer is 2 ms.
func BenchmarkLargeLibrary(b *testing.B) {
	w := newWorld(b)
	for id := 1000; id < 1500; id++ {
		eps := map[string]*store.Ep{}
		for n := 1; id%2 == 0 && n <= 12; n++ {
			eps[fmt.Sprint(n)] = &store.Ep{Pos: 10, Dur: 1400, At: int64(id*100 + n), Mode: model.Sub}
		}
		w.Store.Seed(&store.Title{Show: model.Show{Card: model.Card{ID: id, Title: model.Title{Main: fmt.Sprint("Show ", id)}, Episodes: 12, Status: "FINISHED"}}, Status: model.Watching, Eps: eps})
	}
	for _, path := range []string{"/api/library", "/api/home", "/api/media/1", "/"} {
		w.do("GET", path, "")
		b.Run(path, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if r := w.do("GET", path, ""); r.Code != 200 {
					b.Fatal(r.Code)
				}
			}
		})
	}
}
