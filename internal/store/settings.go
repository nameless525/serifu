package store

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"serifu/internal/host"
	"serifu/internal/model"
)

func Defaults() model.Settings {
	return model.Settings{
		Theme: "system", TitleLang: "english", Mode: model.Sub, Quality: "auto", Player: "app",
		AutoNext: true, HideSpoilers: true, KeepAniCli: true, Prefetch: true, Speed: 1, SyncHistory: true,
		Subs:        model.SubSettings{Shown: true, Size: 1, Color: "yellow", Font: "fansub", Lift: 6, Signs: true},
		DownloadDir: defaultDownloads(), DownloadQuality: "best",
	}
}

func defaultDownloads() string {
	films, err := host.VideosDir()
	if err != nil {
		return "Serifu"
	}
	if host.OnPhone() { // that folder is ours alone
		return films
	}
	return filepath.Join(films, "Serifu")
}

// Clean puts every setting back in range, so hand-edited files and odd requests are harmless.
func Clean(v model.Settings) model.Settings {
	d := Defaults()
	oneOf := func(p *string, def string, ok ...string) {
		for _, o := range ok {
			if *p == o {
				return
			}
		}
		*p = def
	}
	clamp := func(p *float64, lo, hi float64) { *p = min(max(*p, lo), hi) }
	oneOf(&v.Theme, d.Theme, "system", "dark", "light")
	oneOf(&v.TitleLang, d.TitleLang, "english", "romaji")
	oneOf(&v.Quality, d.Quality, "auto", "best", "1080", "720", "480", "worst")
	oneOf(&v.DownloadQuality, d.DownloadQuality, "best", "1080", "720", "480")
	oneOf(&v.Player, d.Player, "app", "mpv", "iina", "vlc", "syncplay")
	oneOf(&v.Subs.Color, d.Subs.Color, "yellow", "white")
	oneOf(&v.Subs.Font, d.Subs.Font, "fansub", "interface")
	if !v.Mode.Valid() {
		v.Mode = d.Mode
	}
	if v.Speed == 0 {
		v.Speed = 1
	}
	clamp(&v.Speed, 0.5, 3)
	clamp(&v.Subs.Size, 0.7, 1.6)
	clamp(&v.Subs.Lift, 0, 30)
	clamp(&v.Subs.Delay, -60, 60)
	v.DownloadDir = expand(v.DownloadDir)
	if !filepath.IsAbs(v.DownloadDir) {
		v.DownloadDir = d.DownloadDir
	}
	v.AniCliPath = expand(v.AniCliPath)
	if v.AniCliPath != "" && !filepath.IsAbs(v.AniCliPath) {
		v.AniCliPath = ""
	}
	return v
}

func expand(p string) string {
	p = strings.TrimSpace(p)
	if rest, ok := strings.CutPrefix(filepath.ToSlash(p), "~/"); ok {
		if home, err := host.Home(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	return p
}

func (s *Store) Settings() model.Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings
}

// Patch applies a deep partial and returns the result.
func (s *Store) Patch(body []byte) (model.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.settings
	if err := json.Unmarshal(body, &next); err != nil {
		return s.settings, model.BadRequest("That is not a valid settings change.")
	}
	s.settings = Clean(next)
	s.touch("settings.json")
	return s.settings, nil
}
