package fetch

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// When a server asks for a pause, not one more request goes out, not even in the moment in which we hear of it.
// The time here is made up, so that it doesn't matter how fast the machine is.
func TestNobodySlipsThroughAClosingGate(t *testing.T) {
	early := 0
	for range 300 {
		synctest.Test(t, func(t *testing.T) {
			g := &fetcher{gate: newGate(4)}
			var (
				mu      sync.Mutex
				begun   int
				refused time.Time
				wg      sync.WaitGroup
			)
			for range 16 {
				wg.Go(func() {
					err := g.insist(t.Context(), func(context.Context) (bool, error) {
						mu.Lock()
						n := begun
						begun++
						if !refused.IsZero() && time.Since(refused) < 60*second {
							early++
						}
						mu.Unlock()
						if n != 0 {
							time.Sleep(second * time.Duration(5+n)) // no two end together
							return false, nil
						}
						time.Sleep(second)
						mu.Lock()
						refused = time.Now()
						mu.Unlock()
						return false, &status{429, 60 * second}
					})
					if err != nil {
						t.Error(err)
					}
				})
			}
			wg.Wait()
		})
	}
	if early > 0 {
		t.Errorf("%d requests in 300 pauses", early)
	}
}
