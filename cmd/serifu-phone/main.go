//go:build inside

// Serifu-phone is the library that the apps for Android and iPhone have inside. It isn't a program: the
// app calls these four from its own language, Swift directly and Java through android.c.
package main

/*
#include <stdlib.h>
*/
import "C"

import (
	"encoding/json"
	"unsafe"

	"serifu/internal/phone"
)

var serifu = phone.New()

// SerifuStart takes a phone.Config as JSON. The answer is {"url":"..."} or {"error":"..."}, for the caller to
// free with SerifuFree. It may take a moment, so not on the thread that draws.
//
//export SerifuStart
func SerifuStart(config *C.char) *C.char {
	var c phone.Config
	answer := map[string]string{}
	err := json.Unmarshal([]byte(C.GoString(config)), &c)
	if err == nil {
		answer["url"], err = serifu.Start(c)
	}
	if err != nil {
		answer = map[string]string{"error": err.Error()}
	}
	data, _ := json.Marshal(answer)
	return C.CString(string(data))
}

// SerifuNext waits for the next thing the app should know, as phone.Next has it. It needs a thread of its
// own. The caller frees the answer.
//
//export SerifuNext
func SerifuNext() *C.char { return C.CString(string(serifu.Next())) }

// SerifuStop saves everything and ends the server, in a few seconds at most.
//
//export SerifuStop
func SerifuStop() { serifu.Stop() }

//export SerifuFree
func SerifuFree(p *C.char) { C.free(unsafe.Pointer(p)) }

func main() {}
