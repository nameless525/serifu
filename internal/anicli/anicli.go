// Package anicli runs the user's own ani-cli and reads what it finds. It is the only part of
// Serifu that knows where video comes from, and all it knows is how to ask ani-cli.
package anicli

import (
	"sync/atomic"

	"serifu/internal/model"
)

// Query asks for one episode.
type Query struct {
	ID    int
	Names []string // every known title, best for searching first
	Ep    string
	Mode  model.Mode
	// Urgent is true while a person is waiting. A prefetch may be promoted while it runs.
	Urgent *atomic.Bool
	Over   bool // the show has ended, so its list of episodes no longer grows
	Fresh  bool // use nothing kept from earlier
	Plain  bool // let ani-cli do everything by itself
	// Spotted hears of a server while ani-cli is still working its way to it, with the browser
	// ani-cli claims to be. The server has no name yet, and may still be dropped.
	Spotted func(agent string, l model.Link)
	// Plays tries the links. When none of a quick result plays, ani-cli is asked again plainly.
	Plays func(*Result) bool
}

// Result is what one run told us.
type Result struct {
	Links []model.Link // in ani-cli's order
	Eps   []string     // every episode it lists; empty when a lone episode skipped the menu
	Agent string       // the User-Agent the script uses
	Quick bool         // Serifu answered for a server, or with a page from earlier
	// Track is set only by the demo, which has no subtitle files to fetch.
	Track *model.CueTrack
}

// Errors, worded for the person watching.
var (
	ErrMissing   = model.Err("no_ani_cli", "ani-cli isn't installed yet.", "Get it here, or run the command for your system.")
	ErrNoMatch   = model.Err("no_match", "ani-cli can't find this title.", "It may be listed under another name, or not at all.")
	ErrNoSources = model.Err("no_sources", "No server has this episode right now.", "Try again in a while, or switch between sub and dub.")
	ErrNotOut    = model.Err("not_out", "This episode isn't available yet.", "New episodes usually appear within a few hours of airing.")
	ErrBlocked   = model.Err("blocked", "The source blocked ani-cli.", "Installing curl-impersonate usually fixes this. See Settings.")
	ErrOffline   = model.Err("offline", "ani-cli can't reach its source.", "Check your connection, then try again.")
	ErrTimeout   = model.Err("timeout", "ani-cli took too long to answer.", "Try again. If it keeps happening, update ani-cli in Settings.")
)
