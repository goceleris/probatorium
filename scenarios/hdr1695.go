package scenarios

// HDR1695 cost lane (throwaway branch ab/hdr1695cost-*, not for merge): the header-heavy HTTP/2 row of the cost read of celeris#1697.
// GET /hdr1695 exists in the servers/celeris_h95* adapters only and answers with get-json-h2's body and ten more response headers, so the
// response does not fit celeris' pre-encoded header block and is built by encodeHeaders. The load shape is get-json-h2's (HTTP/2 prior
// knowledge, 32 connections, 128 requests in flight). Not in StaticScenarioNames: no report table lists it.
func init() {
	Register(&StaticScenario{name: "hdr1695-h2", Method: "GET", Path: "/hdr1695", Connections: 32, HTTP2: true})
}
