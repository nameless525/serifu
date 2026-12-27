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
	subs map[chan []byte]string // the phone that the page is on, "" for this computer
}

func newHub() *hub { return &hub{subs: map[chan []byte]string{}} }

// send tells this computer's pages own, and the phones theirs. nil is not sent.
func (h *hub) send(own, theirs any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	pack := func(v any) (data []byte) {
		if v != nil {
			data, _ = json.Marshal(v)
		}
		return
	}
	var here, away []byte
	for _, id := range h.subs {
		if id == "" && here == nil {
			here = pack(own)
		} else if id != "" && away == nil {
			away = pack(theirs)
		}
	}
	for ch, id := range h.subs {
		data := here
		if id != "" {
			data = away
		}
		if data == nil {
			continue
		}
		select {
		case ch <- data:
		default: // a page this far behind is asleep; it will reconnect and refetch
			delete(h.subs, ch)
			close(ch)
		}
	}
}

func (h *hub) join(phone string) chan []byte {
	ch := make(chan []byte, 64)
	h.mu.Lock()
	h.subs[ch] = phone
	h.mu.Unlock()
	return ch
}

// guests are the phones that have a page open.
func (h *hub) guests() map[string]bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := map[string]bool{}
	for _, id := range h.subs {
		if id != "" {
			out[id] = true
		}
	}
	return out
}

func (h *hub) leave(ch chan []byte) {
	h.mu.Lock()
	delete(h.subs, ch)
	h.mu.Unlock()
}

// Viewers is how many pages of this computer are listening.
func (s *Server) Viewers() (n int) {
	s.events.mu.Lock()
	defer s.events.mu.Unlock()
	for _, phone := range s.events.subs {
		if phone == "" {
			n++
		}
	}
	return n
}

// eventPatience is how long a page may take to accept an event before it is let go.
var eventPatience = 10 * time.Second

func (s *Server) getEvents(w http.ResponseWriter, r *http.Request) error {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("Connection", "close") // the write deadline below must not outlive the stream
	rc := http.NewResponseController(w)
	phone := ""
	if g := guest(r); g != nil {
		phone = g.ID
	}
	ch := s.events.join(phone)
	defer func() {
		s.events.leave(ch)
		if phone != "" {
			go s.PhonesEvent("")
		}
	}()
	if phone != "" {
		go s.PhonesEvent("")
	}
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
		s.toAll(map[string]any{"type": "download-gone", "key": key})
		return
	}
	s.events.send(map[string]any{"type": "download", "item": d}, map[string]any{"type": "download", "item": downloadForPhone(*d)})
	if d.State == "done" {
		s.running.Go(func() { s.readDownload(key) }) // the queue is locked until we return
	}
}

func (s *Server) DoctorEvent(d model.Doctor) {
	s.events.send(map[string]any{"type": "doctor", "doctor": d}, map[string]any{"type": "doctor", "doctor": doctorForPhone(d)})
}

func (s *Server) libraryChanged() { s.toAll(map[string]string{"type": "library"}) }

// toAll is for what names nothing on this computer.
func (s *Server) toAll(v any) { s.events.send(v, v) }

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
			s.toAll(map[string]any{"type": "home", "home": h})
		}
	})
}
