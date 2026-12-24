package server

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"serifu/internal/model"
)

// hub fans events out to every open page.
type hub struct {
	mu   sync.Mutex
	subs map[chan []byte]bool
}

func newHub() *hub { return &hub{subs: map[chan []byte]bool{}} }

func (h *hub) send(v any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.subs) == 0 {
		return
	}
	data, err := json.Marshal(v)
	if err != nil {
		return
	}
	for ch := range h.subs {
		select {
		case ch <- data:
		default: // a page this far behind is asleep; it will reconnect and refetch
			delete(h.subs, ch)
			close(ch)
		}
	}
}

func (h *hub) join() chan []byte {
	ch := make(chan []byte, 64)
	h.mu.Lock()
	h.subs[ch] = true
	h.mu.Unlock()
	return ch
}

func (h *hub) leave(ch chan []byte) {
	h.mu.Lock()
	delete(h.subs, ch)
	h.mu.Unlock()
}

// Viewers is how many pages are listening.
func (s *Server) Viewers() int {
	s.events.mu.Lock()
	defer s.events.mu.Unlock()
	return len(s.events.subs)
}

// eventPatience is how long a page may take to accept an event before it is let go.
var eventPatience = 10 * time.Second

func (s *Server) getEvents(w http.ResponseWriter, r *http.Request) error {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("Connection", "close") // the write deadline below must not outlive the stream
	rc := http.NewResponseController(w)
	ch := s.events.join()
	defer s.events.leave(ch)
	soon := func() { _ = rc.SetWriteDeadline(time.Now().Add(eventPatience)) }
	soon()
	w.Write([]byte("retry: 2000\n\n"))
	rc.Flush()
	beat := time.NewTicker(25 * time.Second)
	defer beat.Stop()
	for {
		select {
		case data, ok := <-ch:
			if !ok {
				return nil
			}
			soon()
			w.Write([]byte("data: "))
			w.Write(data)
			w.Write([]byte("\n\n"))
		case <-beat.C:
			soon()
			w.Write([]byte(":\n\n"))
		case <-r.Context().Done():
			return nil
		}
		if rc.Flush() != nil {
			return nil
		}
	}
}

type resolveEvent struct {
	Type  string     `json:"type"`
	ID    int        `json:"id"`
	Ep    string     `json:"ep"`
	Mode  model.Mode `json:"mode"`
	State string     `json:"state"`
	Ms    int64      `json:"ms,omitempty"`
}

type hasEvent struct {
	Type string     `json:"type"`
	ID   int        `json:"id"`
	Mode model.Mode `json:"mode"`
	Eps  []string   `json:"eps"`
}

type externalEvent struct {
	Type   string  `json:"type"`
	ID     int     `json:"id"`
	Ep     string  `json:"ep"`
	Player string  `json:"player"`
	State  string  `json:"state"`
	Pos    float64 `json:"pos"`
	Dur    float64 `json:"dur"`
}

// DownloadEvent tells the page about one download; a nil item means it is gone.
func (s *Server) DownloadEvent(key string, d *model.Download) {
	if d == nil {
		s.events.send(map[string]any{"type": "download-gone", "key": key})
		return
	}
	s.events.send(map[string]any{"type": "download", "item": d})
	if d.State == "done" {
		s.running.Go(func() { s.readDownload(key) }) // the queue is locked until we return
	}
}

func (s *Server) DoctorEvent(d model.Doctor) {
	s.events.send(map[string]any{"type": "doctor", "doctor": d})
}

func (s *Server) libraryChanged() { s.events.send(map[string]string{"type": "library"}) }

// homeChanged sends a fresh home page, once for a burst of changes.
func (s *Server) homeChanged() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.homeSoon != nil {
		return
	}
	s.homeSoon = time.AfterFunc(200*time.Millisecond, func() {
		s.mu.Lock()
		s.homeSoon = nil
		s.mu.Unlock()
		if h := s.cachedHome(); h != nil {
			s.events.send(map[string]any{"type": "home", "home": h})
		}
	})
}
