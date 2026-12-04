package scenarios

import (
	"github.com/goceleris/loadgen"

	"github.com/goceleris/probatorium/servers"
)

// Streaming scenarios (#159): WebSocket echo / large-echo / hub-broadcast and
// SSE fanout. These are the long-lived bidirectional / server-push workloads
// that the request/response static + chain + driver scenarios do not cover.
//
// SCOPE NOTE — the server side lives here; the loadgen WS/SSE *client* is a
// separate loadgen-repo change. loadgen v1.4.4 has a TLS client but no WS/SSE
// client (loadgen.Config carries no streaming knob). Until that lands these
// scenarios are forward-compatible definitions: they are only ever scheduled
// against adapters that declare WS / SSE (today: celeris only, plus a future
// gorilla-reference adapter), and the runner skips a streaming cell when the
// loadgen build lacks a streaming client rather than recording a bogus 0-RPS
// result. Registering them now keeps the cell-row taxonomy stable so the
// report and CLI filters do not shift when the loadgen client ships.
//
// WIRE CONTRACT the loadgen client must speak (the de-facto spec is the
// probatorium validation package, which already encodes both):
//
//   - WS  — RFC 6455 upgrade + masked client frames. See validation/ws.go
//     (wsUpgradeRequest / wsFrame). Path /ws. A "request" for reporting
//     purposes is one echo round-trip (client frame -> server echo frame).
//   - SSE — an HTTP GET with `Accept: text/event-stream`, server replies with
//     a `text/event-stream` body and pushes `data:` events. See
//     validation/sse.go (sseGetRequest). Path /events. A "request" is one
//     delivered event.

// StreamMode names the three WebSocket modes and the one SSE mode.
const (
	StreamModeWSEcho      = "ws-echo"       // echo each client frame back
	StreamModeWSLargeEcho = "ws-large-echo" // echo, with a raised read limit
	StreamModeWSHub       = "ws-hub"        // server fans a broadcast to all conns
	StreamModeSSEFanout   = "sse-fanout"    // server pushes events to all subscribers
)

// StreamScenario benches a streaming workload. WS modes target /ws; the SSE
// mode targets /events. N is the broadcast / fanout subscriber count for the
// hub and fanout modes — varied by scenario (one route per shape, N driven by
// the loadgen connection count), not by a distinct server route.
type StreamScenario struct {
	name     string
	category string // CategoryWS or CategorySSE
	mode     string // one of the StreamMode* constants
	path     string // "/ws" or "/events"

	// Connections is the number of concurrent streaming connections loadgen
	// should hold open. For hub / fanout modes it doubles as N (the subscriber
	// count the server broadcasts to).
	Connections int

	// MessageSize is the per-message payload size in bytes (echo modes). Zero
	// uses the loadgen default.
	MessageSize int

	// PayloadBytes is the echo payload size the runner asks loadgen for (loadgen.Config.MessageSize). Zero keeps loadgen's own payload of the mode
	// (7 bytes for ws-echo, 64 KiB for ws-large-echo): every row of the base branch has zero. YLANE lane only (needs the loadgen branch that has MessageSize).
	PayloadBytes int
}

// NewStreamScenario constructs a [StreamScenario].
func NewStreamScenario(name, category, mode, path string, connections, messageSize int) *StreamScenario {
	return &StreamScenario{
		name:        name,
		category:    category,
		mode:        mode,
		path:        path,
		Connections: connections,
		MessageSize: messageSize,
	}
}

// NewStreamScenarioSized is NewStreamScenario with an explicit echo payload size in bytes (YLANE lane): both the MessageSize metadata and the PayloadBytes loadgen is told.
func NewStreamScenarioSized(name, category, mode, path string, connections, payloadBytes int) *StreamScenario {
	s := NewStreamScenario(name, category, mode, path, connections, payloadBytes)
	s.PayloadBytes = payloadBytes
	return s
}

// Name implements [Scenario].
func (s *StreamScenario) Name() string { return s.name }

// Category implements [Scenario]. One of [CategoryWS] or [CategorySSE].
func (s *StreamScenario) Category() string { return s.category }

// Mode returns the streaming mode (one of the StreamMode* constants).
func (s *StreamScenario) Mode() string { return s.mode }

// Workload returns the loadgen.Config for this streaming scenario. loadgen
// v1.4.5 drives the WS/SSE protocols via Config.Mode (one of the StreamMode*
// values), reusing the standard worker/latency/timeseries pipeline: each
// completed WS round-trip or delivered SSE event counts as one request.
func (s *StreamScenario) Workload(target string) loadgen.Config {
	conns := s.Connections
	if conns <= 0 {
		conns = 128
	}
	return loadgen.Config{
		URL:         target + s.path,
		Method:      "GET",
		Connections: conns,
		Mode:        s.mode,
		MessageSize: s.PayloadBytes,
	}
}

// Applicable requires the matching streaming capability and plain HTTP/1.1 on
// the wire (the WS upgrade and the SSE long-poll both ride H1). A server that
// only accepts H2C prior-knowledge is skipped.
func (s *StreamScenario) Applicable(fs servers.FeatureSet) bool {
	if !fs.HTTP1 {
		return false
	}
	switch s.category {
	case CategoryWS:
		return fs.WS
	case CategorySSE:
		return fs.SSE
	default:
		return false
	}
}

// Compile-time assertion that StreamScenario satisfies Scenario.
var _ Scenario = (*StreamScenario)(nil)

// StreamScenarioNames is the canonical ordered list of streaming cell-rows.
var StreamScenarioNames = []string{
	"ws-echo",
	"ws-echo-32",
	"ws-echo-1k",
	"ws-echo-4087",
	"ws-echo-4088",
	"ws-echo-16k",
	"ws-echo-64k",
	"ws-echo-1m",
	"ws-large-echo",
	"ws-hub-broadcast-128",
	"ws-hub-broadcast-1024",
	"sse-fanout-128",
	"sse-fanout-1024",
}

func init() {
	Register(NewStreamScenario("ws-echo", CategoryWS, StreamModeWSEcho, "/ws", 128, 256))
	// YLANE lane (throwaway, not for merge): the second connection count of ws-echo (same mode, route and frames as ws-echo; only the connection count differs). The runner maps
	// Connections onto loadgen Workers for every Mode scenario (cmd/runner/main.go buildCellConfig), so no loadgen change is involved.
	Register(NewStreamScenario("ws-echo-32", CategoryWS, StreamModeWSEcho, "/ws", 32, 256))
	// YLANE message-size ladder (throwaway, not for merge): the payload size is asked of loadgen (MessageSize), mode ws-large-echo so the server's read limit is 1 MiB, route /ws. 64 connections
	// like ws-large-echo, 32 for the 1 MiB row (the client allocates and masks every frame). 4087 and 4088 bracket the engines' half-buffer read (BufferSize 8192, WSBigReadDiv 2:
	// a client frame of 4087 payload bytes is 4095 on the wire, one of 4088 is 4096).
	Register(NewStreamScenarioSized("ws-echo-1k", CategoryWS, StreamModeWSLargeEcho, "/ws", 64, 1024))
	Register(NewStreamScenarioSized("ws-echo-4087", CategoryWS, StreamModeWSLargeEcho, "/ws", 64, 4087))
	Register(NewStreamScenarioSized("ws-echo-4088", CategoryWS, StreamModeWSLargeEcho, "/ws", 64, 4088))
	Register(NewStreamScenarioSized("ws-echo-16k", CategoryWS, StreamModeWSLargeEcho, "/ws", 64, 16*1024))
	Register(NewStreamScenarioSized("ws-echo-64k", CategoryWS, StreamModeWSLargeEcho, "/ws", 64, 64*1024))
	Register(NewStreamScenarioSized("ws-echo-1m", CategoryWS, StreamModeWSLargeEcho, "/ws", 32, 1<<20))
	Register(NewStreamScenario("ws-large-echo", CategoryWS, StreamModeWSLargeEcho, "/ws", 64, 64*1024))
	Register(NewStreamScenario("ws-hub-broadcast-128", CategoryWS, StreamModeWSHub, "/ws", 128, 256))
	Register(NewStreamScenario("ws-hub-broadcast-1024", CategoryWS, StreamModeWSHub, "/ws", 1024, 256))
	Register(NewStreamScenario("sse-fanout-128", CategorySSE, StreamModeSSEFanout, "/events", 128, 256))
	Register(NewStreamScenario("sse-fanout-1024", CategorySSE, StreamModeSSEFanout, "/events", 1024, 256))
}
