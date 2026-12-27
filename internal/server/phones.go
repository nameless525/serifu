package server

import (
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"serifu/internal/door"
	"serifu/internal/model"
)

// What this computer's own page says about phones, and how a phone gets in.

func (s *Server) phones() model.Phones {
	v, here := s.Door.Phones(), s.events.guests()
	for i, p := range v.Phones {
		v.Phones[i].Here = here[p.ID]
	}
	return v
}

// PhonesEvent tells the pages of this computer who else is there. in is the name of a phone that was let in
// just now, or "".
func (s *Server) PhonesEvent(in string) {
	s.telling.Lock() // so that the last one sent is also the latest
	defer s.telling.Unlock()
	v := map[string]any{"type": "phones", "phones": s.phones()}
	if in != "" {
		v["joined"] = in
	}
	s.events.send(v, nil)
}

func (s *Server) getPhones(w http.ResponseWriter, r *http.Request) error { return reply(w, s.phones()) }

func (s *Server) putPhones(w http.ResponseWriter, r *http.Request) error {
	var q struct {
		On *bool `json:"on"`
	}
	if err := read(r, 4096, &q); err != nil {
		return err
	}
	if q.On == nil {
		return model.BadRequest("Say whether phones may come in.")
	}
	s.Door.Set(*q.On)
	return reply(w, s.phones())
}

func (s *Server) postPhonesCode(w http.ResponseWriter, r *http.Request) error {
	var q struct {
		Way string `json:"way"`
	}
	if r.ContentLength != 0 {
		if err := read(r, 4096, &q); err != nil {
			return err
		}
	}
	v, err := s.Door.Code(q.Way)
	if err != nil {
		return err
	}
	return reply(w, v)
}

func (s *Server) deletePhone(w http.ResponseWriter, r *http.Request) error {
	s.Door.Remove(r.PathValue("id"))
	return reply(w, s.phones())
}

func (s *Server) getWatching(w http.ResponseWriter, r *http.Request) error {
	return reply(w, map[string][]string{"names": s.Door.Watching()})
}

// postPair lets in a phone that has the secret from the QR code, or the six digits.
func (s *Server) postPair(w http.ResponseWriter, r *http.Request) error {
	var q struct {
		Secret string `json:"secret"`
		Code   string `json:"code"`
	}
	if err := read(r, 4096, &q); err != nil {
		return err
	}
	if strings.TrimSpace(q.Secret+q.Code) == "" {
		return model.BadRequest("Type the six digits that your computer shows.")
	}
	old := ""
	if c, err := r.Cookie(keyCookie); err == nil {
		old = c.Value
	}
	token, err := s.Door.Pair(q.Secret, q.Code, nameOf(r.UserAgent()), old)
	if err != nil {
		return err
	}
	setKey(w, r, token)
	return reply(w, map[string]string{"next": "/"})
}

var (
	androidRe = regexp.MustCompile(`Android[^;)]*;([^)]*)`)
	noModelRe = regexp.MustCompile(`^(K|U|wv|Mobile|Tablet|rv:.*|[a-z]{2}([-_][A-Za-z]{2,4})?)$`)
)

// nameOf is what to call a phone, from what its browser says about itself.
func nameOf(agent string) string {
	has := func(s string) bool { return strings.Contains(agent, s) }
	switch {
	case has("iPhone"):
		return "iPhone"
	case has("iPad"):
		return "iPad"
	case has("Android"):
		if m := androidRe.FindStringSubmatch(agent); m != nil {
			for part := range strings.SplitSeq(m[1], ";") {
				part, _, _ = strings.Cut(part, "Build/")
				part = strings.Join(strings.FieldsFunc(part, func(c rune) bool { return unicode.IsSpace(c) || !unicode.IsPrint(c) }), " ")
				if part != "" && len(part) <= 40 && !noModelRe.MatchString(part) {
					return part
				}
			}
		}
		return "Android phone"
	case has("Macintosh"):
		return "Mac"
	case has("Windows"):
		return "Windows PC"
	}
	return "Another device"
}

// ---- watching

// toPhone marks a phone as watching for as long as video flows to it. A paused one takes nothing.
func (s *Server) toPhone(w http.ResponseWriter, r *http.Request) http.ResponseWriter {
	g := guest(r)
	if g == nil {
		return w
	}
	s.Door.Watch(g)
	return &watcher{ResponseWriter: w, door: s.Door, guest: g, at: time.Now()}
}

type watcher struct {
	http.ResponseWriter
	door  *door.Door
	guest *door.Guest
	at    time.Time
}

func (w *watcher) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	if n > 0 && time.Since(w.at) > 10*time.Second {
		w.at = time.Now()
		w.door.Watch(w.guest)
	}
	return n, err
}

func (w *watcher) Unwrap() http.ResponseWriter { return w.ResponseWriter }
