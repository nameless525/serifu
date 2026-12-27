package serve

import (
	"log/slog"
	"net"
	"sync"
	"time"
)

// sturdy is a listener that can lose its port and get it back.
type sturdy struct {
	again bool // it listens anew by itself

	mu     sync.Mutex
	ln     net.Listener
	closed bool
}

func (s *sturdy) now() (net.Listener, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ln, s.closed
}

func (s *sturdy) Accept() (net.Conn, error) {
	for {
		ln, _ := s.now()
		c, err := ln.Accept()
		if err == nil || !s.again {
			return c, err
		}
		now, closed := s.now()
		if closed {
			return nil, err
		}
		if now == ln { // nobody has opened another one meanwhile
			slog.Info("listening again", "after", err)
			if s.reopen() != nil {
				time.Sleep(time.Second)
			}
		}
	}
}

func (s *sturdy) reopen() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return net.ErrClosed
	}
	at := s.ln.Addr().String()
	s.ln.Close()
	ln, err := net.Listen("tcp4", at)
	if err == nil {
		s.ln = ln
	}
	return err
}

func (s *sturdy) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return s.ln.Close()
}

func (s *sturdy) Addr() net.Addr { ln, _ := s.now(); return ln.Addr() }
