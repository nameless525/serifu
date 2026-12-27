// Serifu is a local front end for ani-cli.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"

	"serifu/internal/host"
	"serifu/internal/serve"
)

var version = "dev"

type config struct {
	serve.Config
	noOpen, app, phones bool
}

func main() {
	serve.Bridge()
	c := config{Config: serve.Config{Version: version}}
	flag.IntVar(&c.Port, "port", serve.UsualPort, "port to listen on, on this computer only")
	flag.BoolVar(&c.noOpen, "no-open", false, "do not open the browser")
	flag.StringVar(&c.State, "state", "", "directory for the library and settings")
	flag.StringVar(&c.AniCli, "ani-cli", "", "path of the ani-cli to use")
	flag.BoolVar(&c.Demo, "demo", false, "try the app with openly licensed films and a made-up library")
	flag.StringVar(&c.Fault, "demo-fault", os.Getenv("SERIFU_DEMO_FAULT"), "make the demo misbehave: "+strings.Join(serve.Faults, ", "))
	flag.IntVar(&c.DevPort, "dev-port", 0, "also accept pages served from this local port")
	flag.BoolVar(&c.app, "app", false, "for Serifu.app: say where the page is as JSON, and stop when standard input ends")
	flag.BoolVar(&c.phones, "phones", false, "let phones in, and show a code for one. It stays on, like the switch in Settings")
	flag.StringVar(&c.PhonesAt, "phones-at", "", "address and port for phones, like 192.168.1.5:4650, instead of all addresses and port 4650")
	showVersion := flag.Bool("version", false, "print the version")
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}
	if flag.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "serifu takes no arguments, only flags. Try --help.")
		os.Exit(2)
	}
	if c.Fault != "" && !slices.Contains(serve.Faults, c.Fault) {
		fmt.Fprintln(os.Stderr, "--demo-fault is one of "+strings.Join(serve.Faults, ", ")+".")
		os.Exit(2)
	}
	if c.phones && c.app {
		fmt.Fprintln(os.Stderr, "--phones is for a terminal. In the app it is in Settings, under Your phone.")
		os.Exit(2)
	}
	if c.Port == 0 { // here it has always meant any
		c.Port = -1
	}
	if err := run(&c); err != nil {
		fmt.Fprintln(os.Stderr, "serifu: "+err.Error())
		os.Exit(1)
	}
}

func run(c *config) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	if c.app {
		c.noOpen, c.AnyPort = true, true
		go func() { io.Copy(io.Discard, os.Stdin); stop() }()
		// The app may be gone while the library is still being saved. Without this, one line in the
		// log would end us there. (Ignoring the signal instead would pass on to ani-cli's pipes.)
		signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	}
	s, err := serve.Start(ctx, c.Config)
	var older *serve.Older
	switch {
	case errors.As(err, &older) && c.app:
		say(map[string]any{"error": "older", "url": older.URL, "version": older.Version})
		os.Exit(1)
	case errors.As(err, &older):
		fmt.Printf("Serifu %s is already running at %s. Close it first to use %s.\n", older.Version, older.URL, version)
		c.open(older.URL)
		return nil
	case ctx.Err() != nil && errors.Is(err, context.Canceled):
		return nil // told to stop while it waited
	case err != nil:
		if c.app {
			say(map[string]any{"error": err.Error()})
		}
		return err
	}
	if c.app {
		say(map[string]any{"url": s.URL(), "joined": s.Joined(), "version": version})
	} else if s.Joined() {
		fmt.Println("Serifu is already running at " + s.URL())
		c.open(s.URL())
	} else {
		fmt.Println("Serifu is at " + s.URL())
		c.open(s.URL())
	}
	if c.phones {
		if err := letIn(s.URL(), os.Stdout, inColour()); err != nil {
			fmt.Fprintln(os.Stderr, "Phones can't get in: "+err.Error())
		}
	}
	if s.Joined() {
		return nil
	}
	return s.Wait()
}

// say prints the one line that the app waits for.
func say(v map[string]any) {
	json.NewEncoder(os.Stdout).Encode(v)
}

func (c *config) open(url string) {
	if !c.noOpen && host.Open(url) != nil {
		fmt.Println("Open that address in your browser.")
	}
}
