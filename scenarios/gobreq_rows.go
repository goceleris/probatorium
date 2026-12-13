package scenarios

import "github.com/goceleris/loadgen"

// GOB1583BREQ rows (13 Dec 2026; declaration CUT/GOB1583BREQ-20261213/DECLARATION-GOB1583BREQ-20261213.md in the release lead's evidence tree): the request-level
// cost of celeris #1583's stream gate at a FIXED request rate. Throwaway branch ab/gob1583breq-*, not for merge. They are registered here rather than in the
// canonical name lists, so the report tables and the other runs are unchanged; a run schedules them only when its cells input names them.
//
// A row is a static row whose Workload sets loadgen.Config.Rate: loadgen then runs in constant-rate mode (one intended dispatch every 1/Rate, latency measured
// from the intended time). The runner builds every cell's loadgen.Config from Scenario.Workload and overlays only Duration, Warmup, Workers and CPUMonitor
// (cmd/runner buildCellConfig), so the Rate reaches loadgen unchanged. No runner or loadgen code is touched.
//
//   - stream-chunked-r10000: GET /chunked, 128 connections, 10,000 requests/s. The celeris adapter's handler writes 16 chunks of 4 KiB through
//     Context.StreamWriter with a Flush after each, without Detach (the path #1583's stream gate counts). About 5.2 Gbit/s on the link.
//   - get-simple-r50000: GET /, 128 connections, 50,000 requests/s. The check row: the plain path #1583 does not touch.

// GOBReqChunkedRate and GOBReqPlainRate are the declared offered loads, in requests per second.
const (
	GOBReqChunkedRate = 10000
	GOBReqPlainRate   = 50000
)

// ratedStatic is a StaticScenario driven at a constant rate.
type ratedStatic struct {
	*StaticScenario
	rate float64
}

// Workload is the static workload with loadgen's constant-rate mode on.
func (r *ratedStatic) Workload(target string) loadgen.Config {
	cfg := r.StaticScenario.Workload(target)
	cfg.Rate = r.rate
	return cfg
}

var _ Scenario = (*ratedStatic)(nil)

func init() {
	Register(&ratedStatic{StaticScenario: &StaticScenario{name: "stream-chunked-r10000", Method: "GET", Path: "/chunked", Connections: 128}, rate: GOBReqChunkedRate})
	Register(&ratedStatic{StaticScenario: &StaticScenario{name: "get-simple-r50000", Method: "GET", Path: "/", Connections: 128}, rate: GOBReqPlainRate})
	clientLoadTable["stream-chunked-r10000"] = LoadHeavy // 64 KiB per response: bandwidth-heavy class, as DSTREAM's stream-chunked
	clientLoadTable["get-simple-r50000"] = LoadHeavy     // the class of get-simple
}
