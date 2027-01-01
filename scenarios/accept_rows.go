package scenarios

// Extra acceptance rows for the idle-gap acceptance run (throwaway branch
// ab/accept-idle-gap-20261230, not for merge).
//
//	z-upload-64k       POST /upload, 64 KiB body, 256 connections, keep-alive
//	z-sse-beside-gets  SSE fan-out (128 subscribers) with a GET / load beside it (companion.go)
//	z-sse-beside-gets-256  the same with the GET companion at 256 connections (CTL control set, throwaway branch
//	                       ab/ctl-20261231; companion.go)
//
// z-upload-64k is post-4k with a 64 KiB body and 256 connections: the method,
// path, keep-alive mode, applicability and error budget are post-4k's, and the
// celeris benchmark server answers it on the route it already has (POST /upload in
// servers/celeris and servers/celeris_v1511 reads the body and replies "OK").
// z-sse-beside-gets is sse-fanout-128 with a second client population beside it;
// see companion.go.
//
// Name: the prefix is "z-", not "a-". The burst column runs its cells in name
// order and the burst row must come first, then the screen cells; "a-upload-64k"
// would sort between "a-burst-512c" and "b-idle-90s-1", ahead of every screen
// cell. "z-" sorts after "ws-echo", the last screen row, so a column that runs it
// runs it after the screen cells.
//
// Both rows are named-only (see [NamedOnly]): "*/*" does not select them, and an include
// pattern that names one, or starts with [AcceptRowPrefix] ("z-*/celeris-adaptive-
// h1-async"), does, through [NamedPrefixer].

// AcceptRowPrefix is the name prefix of the extra acceptance rows, and the
// prefix an include pattern needs to select them.
const AcceptRowPrefix = "z-"

// UploadScenarioName is the 64 KiB POST row.
const UploadScenarioName = AcceptRowPrefix + "upload-64k"

// UploadConnections is the connection count of [UploadScenarioName].
const UploadConnections = 256

// post64KBody is the 64 KiB payload of z-upload-64k, from its own seed so the
// other payloads stay byte-identical.
var post64KBody = makeRandomBody(64*1024, 0xA11CE_64000)

// UploadScenario is the z-upload-64k row: a [StaticScenario] (POST /upload)
// under a name that sorts after the screen cells, named-only.
type UploadScenario struct{ StaticScenario }

// NamedOnly implements [NamedOnly].
func (s *UploadScenario) NamedOnly() bool { return true }

// NamePrefix implements [NamedPrefixer].
func (s *UploadScenario) NamePrefix() string { return AcceptRowPrefix }

var (
	_ Scenario      = (*UploadScenario)(nil)
	_ NamedOnly     = (*UploadScenario)(nil)
	_ NamedPrefixer = (*UploadScenario)(nil)
)

func init() {
	Register(&UploadScenario{StaticScenario{
		name:        UploadScenarioName,
		Method:      "POST",
		Path:        "/upload",
		Body:        post64KBody,
		Connections: UploadConnections,
	}})
}
