package host

import (
	"context"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var labelRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

// LocalName is what other devices in the same network can call this computer, before ".local". "" when it
// has no name that fits there.
func LocalName() string {
	name := localName()
	if name == "" {
		name, _ = os.Hostname()
	}
	name, _, _ = strings.Cut(name, ".")
	if !labelRe.MatchString(name) || strings.EqualFold(name, "localhost") {
		return ""
	}
	return strings.ToLower(name)
}

// ComputerName is what its owner calls it, "" when that is nothing.
func ComputerName() string {
	if name := friendlyName(); name != "" {
		return name
	}
	name, _ := os.Hostname()
	name, _, _ = strings.Cut(name, ".")
	return name
}

// asked runs a program that answers at once, or not at all.
func asked(program string, args ...string) string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, args...)
	Quiet(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
