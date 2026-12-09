package scenarios

// COST1573 lane (celeris#1573 cost gate): throwaway branch ab/cost1573-*, not for merge.
//
// post-4k-512c is the plain POST of post-4k at 512 connections: the matrix has the GET at 512 connections
// (get-simple-512c) and the POST at 128 (post-4k), and the gate reads both at both counts. Same path, same body
// and same loadgen mapping (Workers = Connections) as post-4k; only the connection count differs.
func init() {
	Register(&StaticScenario{
		name:        "post-4k-512c",
		Method:      "POST",
		Path:        "/upload",
		Body:        post4KBody,
		Connections: 512,
	})
}
