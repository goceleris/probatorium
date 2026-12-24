package scenarios

// Scenarios of the StreamWriter pair lane (throwaway branch ab/swpair-*, not for
// merge). Their routes are in servers/celeris_sw*/swpair_routes.go.

func init() {
	// Unmeasured rows are heavy (clientload.go).
	for _, n := range []string{"sw-short", "sw-mw4", "sw-mw4-echo", "sw-short-h2", "sw-sse-end"} {
		clientLoadTable[n] = LoadHeavy
	}
	Register(&StaticScenario{name: "sw-short", Method: "GET", Path: "/sw-short", Connections: 256})
	Register(&StaticScenario{name: "sw-mw4", Method: "GET", Path: "/sw-mw4", Connections: 256})
	Register(&StaticScenario{name: "sw-mw4-echo", Method: "GET", Path: "/sw-mw4-echo", Connections: 256})
	// 32 connections, as the other h2 rows: 128 requests in flight.
	Register(&StaticScenario{name: "sw-short-h2", Method: "GET", Path: "/sw-short", Connections: 32, HTTP2: true})
	// One request per connection: a finished SSE stream ends its connection.
	Register(&StaticScenario{name: "sw-sse-end", Method: "GET", Path: "/sw-sse-end", Connections: 32, DisableKeepAlive: true})
}
