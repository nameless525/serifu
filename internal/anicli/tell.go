package anicli

import (
	"bufio"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net"
	"time"

	"serifu/internal/model"
)

// tip is what a stand-in tells of a server that ani-cli is about to list.
type tip struct {
	URL     string `json:"url"`
	Agent   string `json:"agent"`
	Referer string `json:"referer"`
	Origin  string `json:"origin"`
}

// briefly is how long either end waits for the other. It is only a head start.
const briefly = 400 * time.Millisecond

// tell says it to the run that started us, and returns once that has heard it.
func (t tip) tell(address, secret string) {
	line, err := json.Marshal(t)
	if address == "" || err != nil {
		return
	}
	c, err := net.DialTimeout("tcp", address, briefly)
	if err != nil {
		return
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(briefly))
	_, _ = c.Write(append([]byte(secret+"\n"), append(line, '\n')...))
	_, _ = io.Copy(io.Discard, c)
}

// telephone hears the tips of one run, on a port of this computer. Whoever calls has to know the
// secret, which only the run's own directory has.
type telephone struct {
	spotted func(agent string, l model.Link)
	secret  string
	ln      net.Listener
	done    chan struct{}
}

func (p *telephone) open() (err error) {
	if p.ln, err = net.Listen("tcp4", "127.0.0.1:0"); err != nil {
		return err
	}
	p.secret, p.done = rand.Text(), make(chan struct{})
	go func() {
		defer close(p.done)
		for n := 0; n < maxLinks; {
			c, err := p.ln.Accept()
			if err != nil {
				return
			}
			if t, ok := p.hear(c); ok {
				n++
				p.spotted(t.Agent, model.Link{URL: t.URL, Referer: web(t.Referer), Origin: web(t.Origin), HLS: true})
			}
			c.Close()
		}
	}()
	return nil
}

func (p *telephone) hear(c net.Conn) (t tip, ok bool) {
	_ = c.SetDeadline(time.Now().Add(briefly))
	in := bufio.NewScanner(io.LimitReader(c, 64<<10))
	ok = in.Scan() && subtle.ConstantTimeCompare(in.Bytes(), []byte(p.secret)) == 1 && in.Scan() && json.Unmarshal(in.Bytes(), &t) == nil
	return t, ok && web(t.URL) != ""
}

func (p *telephone) address() string {
	if p.ln == nil {
		return ""
	}
	return p.ln.Addr().String()
}

// close may be called again.
func (p *telephone) close() {
	if p.ln != nil {
		p.ln.Close()
		<-p.done
	}
}
