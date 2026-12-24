package main

import (
	"os"

	"serifu/internal/serve"
)

func main() {
	serve.Bridge()
	forget()
	if err := run(func(s setup) []browser { return usualPlaces(s.profile()).browsers() }, usualPatience); err != nil {
		say(err.Error())
		os.Exit(1)
	}
}
