package main

import (
	"log"
	"runtime"
	"runtime/debug"
)

// P1COST lane (throwaway branch ab/p1cost-*, not for merge): the adapter logs, once at start, the Go toolchain that built it and the celeris module version, so a column's
// server.log proves what that column ran. Identical in every servers/celeris_p1* module of the lane.
func init() {
	log.Printf("celeris: built with %s %s/%s", runtime.Version(), runtime.GOOS, runtime.GOARCH) // every arm must read go1.27.5
	log.Printf("celeris: p1cost lane adapter")
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		log.Printf("celeris: build info unavailable")
		return
	}
	for _, d := range bi.Deps {
		if d.Path == "github.com/goceleris/celeris" {
			v := d.Version
			if d.Replace != nil {
				v = d.Replace.Version
			}
			log.Printf("celeris: module github.com/goceleris/celeris %s", v)
			return
		}
	}
	log.Printf("celeris: github.com/goceleris/celeris not in the build info")
}
