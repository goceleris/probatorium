package scenarios

// Throwaway branch ab/satwide-*, not for merge: the one middleware-chain cell of
// the wide look. chain.go registers no chain scenario; this adds the full chain
// (requestid, logger, recovery, cors, basicauth, csrf, secure, ratelimit,
// timeout, bodylimit) on the small-JSON GET, 128 connections, for this lane.
func init() {
	clientLoadTable["chain-fullstack-get-json"] = LoadHeavy
	Register(NewChainScenario("chain-fullstack-get-json", ChainFullstack, ChainWorkloadGetJSON))
}
