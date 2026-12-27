//go:build inside

package ffmpeg

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// source is a file to read, with what was said about it.
type source struct{ url, format, offset, safe string }

// choice is an option for some streams only: -c:s mov_text.
type choice struct{ streams, value string }

// call is a command line.
type call struct {
	level       int
	quiet       bool // no banner
	over        bool // an output that is there already is replaced
	stats       int  // -1 when nothing was said
	version     bool
	help        *string
	in          []source
	out, format string
	maps        []string
	codecs      []choice
	tags        []choice
	muxing      []choice // options of what writes the file, by name
	without     string   // v, a, s, d
}

var levels = map[string]int{"quiet": -8, "panic": 0, "fatal": 8, "error": 16, "warning": 24, "info": 32, "verbose": 40, "debug": 48, "trace": 56}

// Where an option belongs. The rest are for everything, wherever they stand.
var (
	forInput  = []string{"-protocol_whitelist", "-itsoffset", "-safe"}
	forOutput = []string{"-map", "-c", "-codec", "-vcodec", "-acodec", "-scodec", "-tag", "-vtag", "-atag", "-stag", "-movflags", "-vn", "-an", "-sn", "-dn"}
	forStream = []string{"-c", "-codec", "-tag"}
	alone     = []string{"-y", "-n", "-nostdin", "-hide_banner", "-stats", "-nostats", "-version", "-vn", "-an", "-sn", "-dn"}
	valued    = []string{"-i", "-f", "-v", "-loglevel", "-protocol_whitelist", "-itsoffset", "-safe", "-map", "-c", "-codec", "-vcodec", "-acodec", "-scodec", "-tag", "-vtag", "-atag", "-stag", "-movflags"}
)

// read reads a command line as ffmpeg does: what stands before a file is about that file. It knows the
// part that Serifu and ani-cli use, and anything else is an error, never skipped.
func read(args []string) (c call, err error) {
	c = call{level: levels["info"], stats: -1}
	var now source       // the file whose options are being read
	var mine, its string // the last option only for an input, and only for an output
	allowed := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") || a == "-" {
			switch {
			case c.out != "":
				return c, fmt.Errorf("Only one output is possible here, and %s is another.", a)
			case mine != "":
				return c, fmt.Errorf("Option %s is for an input, and stands before the output %s.", mine, a)
			case a == "":
				return c, fmt.Errorf("The output has no name.")
			}
			c.out, c.format = a, now.format
			now, its = source{}, ""
			continue
		}
		if a == "-h" || a == "-help" || a == "--help" { // its value may be missing
			about := ""
			if i+1 < len(args) {
				i++
				about = args[i]
			}
			c.help = &about
			continue
		}
		name, streams, some := strings.Cut(a, ":")
		if !slices.Contains(alone, name) && !slices.Contains(valued, name) || some && !slices.Contains(forStream, name) {
			return c, fmt.Errorf("Unrecognized option '%s'.", a[1:])
		}
		value := ""
		if slices.Contains(valued, name) {
			if i++; i == len(args) {
				return c, fmt.Errorf("Missing argument for option '%s'.", a[1:])
			}
			value = args[i]
			if strings.ContainsRune(value, 0) {
				return c, fmt.Errorf("The argument of option '%s' has a zero in it.", a[1:])
			}
		}
		if slices.Contains(forInput, name) {
			mine = a
		} else if slices.Contains(forOutput, name) {
			its = a
		}
		switch name {
		case "-y", "-n":
			c.over = name == "-y"
		case "-nostdin": // nobody is ever asked anything here
		case "-hide_banner":
			c.quiet = true
		case "-stats":
			c.stats = 1
		case "-nostats":
			c.stats = 0
		case "-version":
			c.version = true
		case "-v", "-loglevel":
			n, known := levels[value]
			if !known {
				if n, err = strconv.Atoi(value); err != nil {
					return c, fmt.Errorf("Invalid loglevel \"%s\".", value)
				}
			}
			c.level = n
		case "-f":
			now.format = value
		case "-itsoffset":
			now.offset = value
		case "-safe":
			now.safe = value
		case "-protocol_whitelist":
			allowed = value
		case "-i":
			if its != "" {
				return c, fmt.Errorf("Option %s is for an output, and stands before the input %s.", its, value)
			}
			needs := "file"
			if isPipe(value) {
				needs = "pipe"
			}
			if allowed != "" && !slices.Contains(strings.Split(allowed, ","), needs) {
				return c, fmt.Errorf("Protocol '%s' not on whitelist '%s'!", needs, allowed)
			}
			now.url = value
			c.in = append(c.in, now)
			now, mine, allowed = source{}, "", ""
		case "-map":
			c.maps = append(c.maps, value)
		case "-c", "-codec":
			c.codecs = append(c.codecs, choice{streams, value})
		case "-vcodec", "-acodec", "-scodec":
			c.codecs = append(c.codecs, choice{name[1:2], value})
		case "-tag":
			c.tags = append(c.tags, choice{streams, value})
		case "-vtag", "-atag", "-stag":
			c.tags = append(c.tags, choice{name[1:2], value})
		case "-movflags":
			c.muxing = append(c.muxing, choice{name[1:], value})
		case "-vn", "-an", "-sn", "-dn":
			c.without += name[1:2]
		}
	}
	if mine != "" || its != "" || now.format != "" {
		return c, fmt.Errorf("There are options after the last file.")
	}
	return c, nil
}

// isPipe says whether an address is this run's own input or output. pipe:7 would be a handle of the whole
// program, so nobody gets that.
func isPipe(url string) bool { return url == "-" || strings.HasPrefix(url, "pipe:") }
