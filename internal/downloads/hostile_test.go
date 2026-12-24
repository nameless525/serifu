package downloads

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"serifu/internal/model"
)

// The key becomes a directory that is emptied, so one read from a damaged file must not choose it.
func TestKeysFromDiskAreNotTrusted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "downloads.json")
	os.WriteFile(path, []byte(`[{"key":"/../../Documents","id":1,"ep":"1","mode":"sub","state":"queued"},
		{"key":"2-1-sub","id":2,"ep":"../x","mode":"sub","state":"queued"},{"key":"3-1-sub","id":3,"ep":"1","mode":"","state":"queued"},
		{"key":"4-1-sub","id":4,"ep":"1","mode":"sub","state":"done"},{"key":"4-1-sub","id":4,"ep":"1","mode":"sub","state":"done"}]`), 0o600)
	got := map[string]int{}
	for _, d := range Open(path, &fake{}, t.TempDir).List() {
		got[d.Key]++
	}
	if len(got) != 2 || got["1-1-sub"] != 1 || got["4-1-sub"] != 1 {
		t.Errorf("%v", got)
	}
}

// A progress notice already on its way must not arrive after the one that says it was cancelled.
func TestCancelIsTheLastWord(t *testing.T) {
	q := Open(filepath.Join(t.TempDir(), "downloads.json"), &fake{}, t.TempDir)
	var mu sync.Mutex
	var last string
	moving := make(chan bool, 1)
	q.Notify(func(_ string, d *model.Download) {
		state := d.State
		if state == "downloading" {
			moving <- true
			time.Sleep(50 * time.Millisecond)
		}
		mu.Lock()
		last = state
		mu.Unlock()
	})
	go q.Start(t.Context())
	q.Add(job("9"))
	<-moving
	q.Remove("1-9-sub", true)
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if last != "cancelled" {
		t.Errorf("the page was last told %q", last)
	}
}
