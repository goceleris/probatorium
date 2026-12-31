package main

import (
	"runtime/debug"
)

// celerisModulePath is the library every bench column is built against.
const celerisModulePath = "github.com/goceleris/celeris"

// celerisModuleVersion returns the version of the celeris dependency recorded
// in bi (the replacement's version, with " (replaced)" after it, when the
// dependency carries a Replace), or "unknown" when bi is absent or does not
// list the dependency.
func celerisModuleVersion(bi *debug.BuildInfo, ok bool) string {
	if !ok || bi == nil {
		return "unknown"
	}
	for _, dep := range bi.Deps {
		if dep == nil || dep.Path != celerisModulePath {
			continue
		}
		if dep.Replace != nil {
			return dep.Replace.Version + " (replaced)"
		}
		return dep.Version
	}
	return "unknown"
}

// celerisModuleLine is the startup log line that names the celeris version
// this binary was built against: server.log carries it, so a column's binary
// is identified by the build info and not only by its label.
func celerisModuleLine() string {
	return "celeris: module " + celerisModulePath + " " + celerisModuleVersion(debug.ReadBuildInfo())
}
