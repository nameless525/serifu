package meta

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"serifu/internal/fsx"
	"serifu/internal/model"
)

func (c *Client) getJSON(ctx context.Context, url string, out any) (status int, err error) {
	ctx, cancel := context.WithTimeout(ctx, apiTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", c.agent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, ErrOffline
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return resp.StatusCode, json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(out)
}

// EpInfo is what ani.zip knows about one episode.
type EpInfo struct {
	N        string `json:"n"`
	Title    string `json:"title,omitempty"`
	Synopsis string `json:"synopsis,omitempty"`
	Still    string `json:"still,omitempty"`
	AiredAt  int64  `json:"airedAt,omitempty"`
	Minutes  int    `json:"minutes,omitempty"`
}

func epsKey(id int) string { return "eps/" + strconv.Itoa(id) }

func (c *Client) PeekEpisodes(id int) []EpInfo {
	v, _, _ := Peek[[]EpInfo](c.Cache, epsKey(id))
	return v
}

// ReadEpisodes is PeekEpisodes for a look at very many shows, which would push everything else out of memory.
func (c *Client) ReadEpisodes(id int) []EpInfo {
	var d onDisk[[]EpInfo]
	_ = fsx.ReadJSON(c.path(epsKey(id)), &d)
	return d.V
}

func (c *Client) Episodes(ctx context.Context, id int, ttl time.Duration) ([]EpInfo, error) {
	return Get(ctx, c.Cache, epsKey(id), ttl, func(ctx context.Context) ([]EpInfo, error) {
		var d struct {
			Episodes map[string]struct {
				Title      map[string]string
				AirDateUtc string
				Runtime    int
				Overview   string
				Image      string
			}
		}
		status, err := c.getJSON(ctx, fmt.Sprintf("%s/mappings?anilist_id=%d", c.ZipURL, id), &d)
		if err != nil && status != http.StatusNotFound {
			return nil, err
		}
		out := []EpInfo{}
		for n, e := range d.Episodes {
			if !model.ValidEp(n) {
				continue // specials are "S1", "T1" and so on
			}
			i := EpInfo{N: n, Title: strings.ReplaceAll(cmp.Or(e.Title["en"], e.Title["x-jat"]), "`", "'"), Synopsis: strings.ReplaceAll(e.Overview, "`", "'"), Still: e.Image, Minutes: e.Runtime}
			if !strings.HasPrefix(i.Still, "https://") {
				i.Still = ""
			}
			if t, err := time.Parse(time.RFC3339, e.AirDateUtc); err == nil {
				i.AiredAt = t.Unix()
			}
			out = append(out, i)
		}
		slices.SortFunc(out, func(a, b EpInfo) int { return cmp.Compare(model.EpNum(a.N), model.EpNum(b.N)) })
		if c.MetEpisodes != nil {
			c.MetEpisodes(id, out)
		}
		return out, nil
	})
}

// Skips asks AniSkip for the opening, ending and recap. An empty answer is remembered as well.
func (c *Client) Skips(ctx context.Context, mal int, ep string, length float64) ([]model.Skip, error) {
	if mal == 0 {
		return []model.Skip{}, nil
	}
	return Get(ctx, c.Cache, skipKey(mal, ep), 30*24*time.Hour, func(ctx context.Context) ([]model.Skip, error) {
		var d struct {
			Results []struct {
				Interval struct{ StartTime, EndTime float64 }
				SkipType string
			}
		}
		u := fmt.Sprintf("%s/v2/skip-times/%d/%s?types[]=op&types[]=ed&types[]=recap&types[]=mixed-op&types[]=mixed-ed&episodeLength=%.0f", c.SkipURL, mal, ep, length)
		status, err := c.getJSON(ctx, u, &d)
		if err != nil && status != http.StatusNotFound {
			return nil, err
		}
		out := []model.Skip{}
		for _, r := range d.Results {
			kind := strings.TrimPrefix(r.SkipType, "mixed-")
			if r.Interval.EndTime <= r.Interval.StartTime || slices.ContainsFunc(out, func(s model.Skip) bool { return s.Kind == kind }) {
				continue
			}
			out = append(out, model.Skip{Kind: kind, S: r.Interval.StartTime, E: r.Interval.EndTime})
		}
		slices.SortFunc(out, func(a, b model.Skip) int { return cmp.Compare(a.S, b.S) })
		return out, nil
	})
}

func skipKey(mal int, ep string) string { return fmt.Sprintf("skips/%d-%s", mal, ep) }

func (c *Client) PeekSkips(mal int, ep string) []model.Skip {
	v, _, _ := Peek[[]model.Skip](c.Cache, skipKey(mal, ep))
	return v
}

// Flags are Jikan's filler and recap marks, by episode number.
type Flags struct {
	Filler, Recap []int
}

func fillKey(mal int) string { return "filler/" + strconv.Itoa(mal) }

func (c *Client) PeekFlags(mal int) (Flags, bool) {
	v, _, ok := Peek[Flags](c.Cache, fillKey(mal))
	return v, ok
}

// FetchFlags runs in the background: Jikan is slow, limited and often down. done is called when
// there is something new.
func (c *Client) FetchFlags(mal int, done func()) {
	if mal == 0 {
		return
	}
	if _, at, ok := Peek[Flags](c.Cache, fillKey(mal)); ok && !old(at, 7*24*time.Hour) {
		return
	}
	f := start(c.Cache, fillKey(mal), func(ctx context.Context) (Flags, error) {
		var out Flags
		for p := 1; p <= 20; p++ {
			var d struct {
				Pagination struct {
					HasNextPage bool `json:"has_next_page"`
				}
				Data []struct {
					MalID         int `json:"mal_id"`
					Filler, Recap bool
				}
			}
			if _, err := c.getJSON(ctx, fmt.Sprintf("%s/v4/anime/%d/episodes?page=%d", c.JikanURL, mal, p), &d); err != nil {
				return out, err
			}
			for _, e := range d.Data {
				if e.Filler {
					out.Filler = append(out.Filler, e.MalID)
				}
				if e.Recap {
					out.Recap = append(out.Recap, e.MalID)
				}
			}
			if !d.Pagination.HasNextPage {
				break
			}
			select {
			case <-time.After(400 * time.Millisecond): // three requests a second at most
			case <-ctx.Done():
				return out, ctx.Err()
			}
		}
		return out, nil
	}, false)
	go func() {
		<-f.done
		if fl, _ := f.val.(Flags); f.err == nil && len(fl.Filler)+len(fl.Recap) > 0 {
			done()
		}
	}()
}
