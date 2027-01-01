package scenarios

import "strconv"

// The curve rows: five existing workload shapes at a ladder of connection
// counts, to measure per shape how the epoll engine compares with the io_uring
// engine as the number of connections per event loop grows
// (throwaway branch ab/accept-idle-gap-20261230, not for merge).
//
// Each row is its base scenario with a new name and a new connection count
// and nothing else: the method, path, body, keep-alive mode, applicability
// and error budget are the base row's, so the celeris benchmark server answers
// them on the routes it already has (servers/celeris and
// servers/celeris_v1511: GET / and POST /upload in server.go, GET /sw-short and
// GET /sw-mw4-echo in streamwriter_routes.go) and no server changes.
//
//	curve-get-simple-<N>c    GET /            (get-simple, get-simple-128c)
//	curve-post-4k-<N>c       POST /upload, 4 KiB body (post-4k)
//	curve-churn-close-<N>c   GET /, Connection: close (churn-close)
//	curve-sw-short-<N>c      GET /sw-short (sw-short)
//	curve-sw-mw4-echo-<N>c   GET /sw-mw4-echo (sw-mw4-echo)
//
// They are named-only (see [NamedOnly]): "*/*" does not select them, and an
// include pattern that starts with [CurvePrefix] ("curve-*/celeris-epoll-h1-
// async") does, through [NamedPrefixer].

// CurvePrefix is the name prefix of every curve row, and the prefix an
// include pattern needs to select them.
const CurvePrefix = "curve-"

// CurveConnections is the connection-count ladder of every curve shape.
var CurveConnections = []int{16, 32, 64, 96, 128, 192, 256, 384}

// CurveShapes are the base scenarios the curve rows copy, in name order.
var CurveShapes = []string{"churn-close", "get-simple", "post-4k", "sw-mw4-echo", "sw-short"}

// CurveName is the name of the curve row of shape at n connections.
func CurveName(shape string, n int) string {
	return CurvePrefix + shape + "-" + strconv.Itoa(n) + "c"
}

// CurveScenarioNames is every curve row, by shape and then by ladder step.
var CurveScenarioNames = func() []string {
	var out []string
	for _, shape := range CurveShapes {
		for _, n := range CurveConnections {
			out = append(out, CurveName(shape, n))
		}
	}
	return out
}()

// CurveStaticScenario is a curve row of a [StaticScenario] shape (post-4k,
// churn-close).
type CurveStaticScenario struct{ StaticScenario }

// NamedOnly implements [NamedOnly].
func (s *CurveStaticScenario) NamedOnly() bool { return true }

// NamePrefix implements [NamedPrefixer].
func (s *CurveStaticScenario) NamePrefix() string { return CurvePrefix }

// CurveConcurrencyScenario is a curve row of the get-simple shape, a
// [ConcurrencyScenario] (GET /, plain H1).
type CurveConcurrencyScenario struct{ ConcurrencyScenario }

// NamedOnly implements [NamedOnly].
func (s *CurveConcurrencyScenario) NamedOnly() bool { return true }

// NamePrefix implements [NamedPrefixer].
func (s *CurveConcurrencyScenario) NamePrefix() string { return CurvePrefix }

// CurveStreamWriterScenario is a curve row of a [StreamWriterScenario] shape
// (sw-short, sw-mw4-echo): it keeps their Applicable (HTTP1 and StreamWriter).
type CurveStreamWriterScenario struct{ StreamWriterScenario }

// NamedOnly implements [NamedOnly].
func (s *CurveStreamWriterScenario) NamedOnly() bool { return true }

// NamePrefix implements [NamedPrefixer].
func (s *CurveStreamWriterScenario) NamePrefix() string { return CurvePrefix }

var (
	_ Scenario      = (*CurveStaticScenario)(nil)
	_ Scenario      = (*CurveConcurrencyScenario)(nil)
	_ Scenario      = (*CurveStreamWriterScenario)(nil)
	_ NamedOnly     = (*CurveStaticScenario)(nil)
	_ NamedOnly     = (*CurveConcurrencyScenario)(nil)
	_ NamedOnly     = (*CurveStreamWriterScenario)(nil)
	_ NamedPrefixer = (*CurveStaticScenario)(nil)
	_ NamedPrefixer = (*CurveConcurrencyScenario)(nil)
	_ NamedPrefixer = (*CurveStreamWriterScenario)(nil)
)

func init() {
	for _, n := range CurveConnections {
		Register(&CurveConcurrencyScenario{ConcurrencyScenario{
			name:        CurveName("get-simple", n),
			Method:      "GET",
			Path:        "/",
			Connections: n,
		}})
		Register(&CurveStaticScenario{StaticScenario{
			name:        CurveName("post-4k", n),
			Method:      "POST",
			Path:        "/upload",
			Body:        post4KBody,
			Connections: n,
		}})
		Register(&CurveStaticScenario{StaticScenario{
			name:             CurveName("churn-close", n),
			Method:           "GET",
			Path:             "/",
			Connections:      n,
			DisableKeepAlive: true,
		}})
		for _, sw := range StreamWriterScenarioNames {
			Register(&CurveStreamWriterScenario{StreamWriterScenario{StaticScenario{
				name:        CurveName(sw, n),
				Method:      "GET",
				Path:        "/" + sw,
				Connections: n,
			}}})
		}
	}
}
