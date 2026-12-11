package scenarios

// LINGERCOST lane (throwaway branch ab/lingercost-*, not for merge): the server-close row of the cost read of celeris#1698.
// GET /srvclose1698 exists in the servers/celeris_lc* adapters only; its handler answers every request with Connection: close. The client is a keep-alive
// client (the request carries Connection: keep-alive), so the close is the server's: loadgen reads the response's Connection: close, waits up to 50 ms for the
// server's FIN (h1client.go closeAfterPeer) and counts a connection it had to reset in close_aborts, so a server that really ends the connection after its
// response keeps close_aborts at 0 and the next request of the slot dials a fresh connection, as churn-close's does. The load shape is churn-close's (32 connections).
// Not in StaticScenarioNames: no report table lists it.
func init() {
	Register(&StaticScenario{name: "srvclose-1698", Method: "GET", Path: "/srvclose1698", Connections: 32})
}
