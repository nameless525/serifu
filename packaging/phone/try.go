//go:build ignore

// The demo as the phone apps have it, for a browser on a computer:
//
//	go run packaging/phone/try.go android 5210
//
// It prints the address and the core's events, until it is stopped. Without a phone's own things: full
// screen, the small window and sharing are the app's.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"

	"serifu/internal/phone"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("try.go <android|ios> <port>")
	}
	port, err := strconv.Atoi(os.Args[2])
	if err != nil {
		log.Fatal(err)
	}
	dir, err := os.MkdirTemp("", "serifu-phone-")
	if err != nil {
		log.Fatal(err)
	}
	in := func(name string) string { return filepath.Join(dir, name) }
	p := phone.New()
	address, err := p.Start(phone.Config{System: os.Args[1], State: in("state"), Tools: in("tools"), Videos: in("videos"), Pictures: in("pictures"),
		Temp: in("temp"), Port: port, Demo: true, Version: "dev"})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(address)
	for {
		fmt.Println(string(p.Next()))
	}
}
