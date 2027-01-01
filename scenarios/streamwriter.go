package scenarios

import (
	"path"
	"strings"

	"github.com/goceleris/probatorium/servers"
)

// The streaming rows of the closing screen against celeris v1.5.11: one short
// response written through celeris's StreamWriter (WriteHeader, one Write,
// Close) on kept HTTP/1.1 connections. sw-short gives WriteHeader its
// content-type only; sw-mw4-echo has a route middleware set four response
// headers and passes them to WriteHeader with it. Their routes are in
// streamwriter_routes.go of servers/celeris and servers/celeris_v1511.
//
// They are named-only (see [NamedOnly]): "*/*", which the routine tiers and
// the full grid run, does not select them.

// StreamWriterScenario is a static GET on a route that answers through the
// StreamWriter.
type StreamWriterScenario struct{ StaticScenario }

// Applicable requires the StreamWriter routes, over plain HTTP/1.1.
func (s *StreamWriterScenario) Applicable(fs servers.FeatureSet) bool {
	return fs.HTTP1 && fs.StreamWriter
}

// NamedOnly implements [NamedOnly].
func (s *StreamWriterScenario) NamedOnly() bool { return true }

// NamedOnly is implemented by a scenario that no wildcard selects: a cell glob
// runs it only through an include pattern whose scenario part is its name.
type NamedOnly interface{ NamedOnly() bool }

// IsNamedOnly reports whether a cell glob has to name s to run it.
func IsNamedOnly(s Scenario) bool {
	n, ok := s.(NamedOnly)
	return ok && n.NamedOnly()
}

// NamedPrefixer is implemented by a named-only scenario of a family that a glob
// may name by a common prefix: an include pattern that starts with NamePrefix()
// and whose scenario part (before the "/") matches the scenario's name selects
// it, as does a pattern that starts with its own name and "/".
type NamedPrefixer interface{ NamePrefix() string }

// SelectablePatterns returns the include patterns of a cell glob (over
// "<scenario>/<server>") that may select s: all of them, or, for a named-only
// scenario, those that name it (or, for a [NamedPrefixer], start with its
// family prefix and have a scenario part that matches its name). Exclude
// patterns are not affected.
func SelectablePatterns(s Scenario, include []string) []string {
	if !IsNamedOnly(s) {
		return include
	}
	prefix := ""
	if np, ok := s.(NamedPrefixer); ok {
		prefix = np.NamePrefix()
	}
	var out []string
	for _, p := range include {
		if strings.HasPrefix(p, s.Name()+"/") {
			out = append(out, p)
			continue
		}
		if prefix == "" || !strings.HasPrefix(p, prefix) {
			continue
		}
		if sc, _, ok := strings.Cut(p, "/"); ok {
			if m, _ := path.Match(sc, s.Name()); m {
				out = append(out, p)
			}
		}
	}
	return out
}

// StreamWriterScenarioNames is the ordered list of the StreamWriter rows.
var StreamWriterScenarioNames = []string{"sw-short", "sw-mw4-echo"}

func init() {
	for _, name := range StreamWriterScenarioNames {
		Register(&StreamWriterScenario{StaticScenario{
			name:        name,
			Method:      "GET",
			Path:        "/" + name,
			Connections: 256,
		}})
	}
}
