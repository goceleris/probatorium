package main

import (
	"log"
	"runtime/debug"
)

// SSEFAN lane (throwaway branch ab/sf-pair-*, not for merge): the adapter logs the celeris module version it was built with, once at start, so a column's server.log proves which pin
// (main, the idle variant, the loop variant) that column ran. Identical in every servers/celeris* module of the lane.
func init() {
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
