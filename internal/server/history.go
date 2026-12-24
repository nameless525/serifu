package server

import (
	"context"
	"log/slog"
	"os"
	"time"

	"serifu/internal/model"
	"serifu/internal/store"
)

func removeFile(p string) {
	if err := os.Remove(p); err != nil {
		slog.Warn("could not delete", "file", p, "err", err)
	}
}

// How often to look at ani-cli's history, and when to read it again after AniList could not be reached.
var historyLook, historyRetry = 5 * time.Second, time.Minute

// watchHistory follows ani-cli's own history file, so what is watched there shows up here.
// A look every few seconds is one stat call, which is cheaper than a watcher per platform.
func (s *Server) watchHistory(ctx context.Context) {
	if s.Demo {
		return
	}
	var seen, again time.Time
	t := time.NewTicker(historyLook)
	defer t.Stop()
	for {
		if s.Store.Settings().SyncHistory {
			path := store.HistoryPath()
			if i, err := os.Stat(path); err == nil && (!i.ModTime().Equal(seen) || !again.IsZero() && time.Now().After(again)) {
				seen, again = i.ModTime(), time.Time{}
				if !s.readHistory(ctx, path, seen) {
					again = time.Now().Add(historyRetry)
				}
			}
		}
		select {
		case <-t.C:
		case <-ctx.Done():
			return
		}
	}
}

// readHistory returns false when it should be tried again later.
func (s *Server) readHistory(ctx context.Context, path string, at time.Time) bool {
	news, err := s.Store.HistoryNews(path)
	if err != nil {
		slog.Warn("could not read ani-cli's history", "err", err)
		return false
	}
	if len(news) == 0 {
		return true
	}
	shows := map[int]model.Show{}
	var ids []int
	for _, h := range news {
		if t, ok := s.Store.Title(h.ID); ok {
			shows[h.ID] = t.Show
		} else {
			ids = append(ids, h.ID)
		}
	}
	found, err := s.Meta.ByID(ctx, ids)
	for _, x := range found {
		shows[x.ID] = x
	}
	if s.Store.Adopt(news, shows, at.Unix()) > 0 {
		s.libraryChanged()
		s.homeChanged()
	}
	if err != nil { // the unknown titles stay news until AniList can name them
		slog.Info("some of ani-cli's history will be read later", "err", err)
	}
	return err == nil
}

func (s *Server) writeHistory(show model.Show, ep string) {
	if s.Demo || !s.Store.Settings().SyncHistory {
		return
	}
	if err := s.Store.WriteHistory(store.HistoryPath(), show.ID, ep, show.Title.Main); err != nil {
		slog.Warn("could not update ani-cli's history", "err", err)
	}
}
