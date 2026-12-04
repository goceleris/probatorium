package scenarios

// DSTREAM rows (7 Dec 2026; declaration CUT/DSTREAM/DSTREAM-DECLARATION-20261207.md in the release lead's evidence tree): the streaming cost pair of
// celeris #1583. Throwaway branch ab/dstream-*, not for merge. They are registered here rather than in the canonical name lists, so the report
// tables and the other runs are unchanged; a run schedules them only when its cells input names them.
//
//   - sse-fanout-64: like sse-fanout-128, with 64 subscribers.
//   - stream-chunked: GET /chunked, 128 connections; the celeris adapter's handler writes 16 chunks of 4 KiB through Context.StreamWriter
//     with a Flush after each, without Detach (the path #1583's stream gate counts). Only the celeris adapters serve /chunked.

func init() {
	Register(NewStreamScenario("sse-fanout-64", CategorySSE, StreamModeSSEFanout, "/events", 64, 256))
	Register(&StaticScenario{name: "stream-chunked", Method: "GET", Path: "/chunked", Connections: 128})
	clientLoadTable["sse-fanout-64"] = LoadLight  // like sse-fanout-128: a server-tick-bound fan-out rate
	clientLoadTable["stream-chunked"] = LoadHeavy // 64 KiB per response: bandwidth-heavy like the large rows
}
