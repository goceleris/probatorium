package main

import (
	"log"
	"runtime"
	"runtime/debug"
)

// The adapter logs, once at start, the Go toolchain that built it and the celeris
// module version, so that a column's server.log shows what that column ran.
func init() {
	log.Printf("celeris: built with %s %s/%s", runtime.Version(), runtime.GOOS, runtime.GOARCH)
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		log.Printf("celeris: build info unavailable")
		return
	}
	for _, d := range bi.Deps {
		if d.Path == "github.com/goceleris/celeris" {
			v := d.Version
			if d.Replace != nil {
				v = "replaced:" + d.Replace.Path
			}
			log.Printf("celeris: swpair module github.com/goceleris/celeris %s", v)
			return
		}
	}
	log.Printf("celeris: github.com/goceleris/celeris not in the build info")
}
