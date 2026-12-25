package main

import (
	"fmt"
	"log"
	"reflect"

	"github.com/goceleris/celeris"
)

// Random-layout builds of the StreamWriter pair lane (throwaway branch ab/swrl*,
// not for merge), byte-identical in every servers/celeris_rl* module. The linker
// sets swpairLayoutSeed with the same -ldflags that carry -randlayout; the
// addresses of a few hot functions show that the layout really moved in the
// binary that ran (it is stripped, so nm cannot show it). Logged once, at start.
var swpairLayoutSeed = "none"

func init() {
	at := func(f any) string { return fmt.Sprintf("0x%x", reflect.ValueOf(f).Pointer()) }
	log.Printf("celeris: swpair layout seed=%s StreamWriter=%s String=%s WriteHeader=%s Write=%s Close=%s", swpairLayoutSeed,
		at((*celeris.Context).StreamWriter), at((*celeris.Context).String), at((*celeris.StreamWriter).WriteHeader),
		at((*celeris.StreamWriter).Write), at((*celeris.StreamWriter).Close))
}
