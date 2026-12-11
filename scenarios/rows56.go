package scenarios

// ROWS56 cost lane (throwaway branch ab/rows56cost-*, not for merge): requests for a path no route matches, for the cost read of celeris#1689 and
// celeris#1690. The servers/celeris_r56* adapters answer it from their NotFound handler with 200 (loadgen counts 400 and above as errors), so the request
// runs the unmatched chain and the cell has a rate and a latency. The shapes are get-simple's (H1, 128 connections) and get-json-h2's (HTTP/2 prior
// knowledge, 32 connections, 128 requests in flight). Not in StaticScenarioNames: no report table lists them.
func init() {
	Register(&StaticScenario{name: "r56-miss", Method: "GET", Path: "/r56-missing", Connections: 128})
	Register(&StaticScenario{name: "r56-miss-h2", Method: "GET", Path: "/r56-missing", Connections: 32, HTTP2: true})
}
