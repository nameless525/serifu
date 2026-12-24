package main

import (
	"context"
	"errors"
	"os"

	"serifu/internal/serve"
)

func main() {
	serve.Bridge()
	forget()
	if err := run(func(s setup) []browser { return usualPlaces(s.profile()).browsers() }, usualPatience); err != nil {
		if !errors.Is(err, errTold) {
			say(context.Background(), err.Error())
		}
		os.Exit(1)
	}
}
