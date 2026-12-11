package main

import (
	"log"
	"runtime"
	"runtime/debug"
)

// Y1517 lane (throwaway branch ab/y1517-*, not for merge): the adapter logs, once at start, the Go toolchain that built it, the -tags it was built with and the celeris module version,
// so a column's server.log proves what that column ran. Identical in every servers/celeris_y17* module of the lane.
func init() {
	log.Printf("celeris: built with %s %s/%s", runtime.Version(), runtime.GOOS, runtime.GOARCH) // Y1517: every arm must read go1.27.5
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		log.Printf("celeris: build info unavailable")
		return
	}
	tags := "(none)"
	for _, st := range bi.Settings {
		if st.Key == "-tags" {
			tags = st.Value
		}
	}
	log.Printf("celeris: build -tags=%s", tags) // YIELDGATE lane: proof in server.log of the tag the Deploy hook built (yieldnop, yieldoff or none)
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
