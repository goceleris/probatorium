module github.com/goceleris/probatorium/servers/celeris_fixa

// The fixed head of celeris PR 1879 (commit 7822121c72b7404a6a15247b43175721673cedc8), pinned for the CTL control set
// (throwaway branch ab/ctl-20261231, not for merge). servers.CtlFixaVersion (servers/ctl_columns.go) must equal the
// celeris version of the require line below: TestCtlFixaPinMatchesTheRegistryVersion checks it.

go 1.27.4

require (
	github.com/goceleris/celeris v1.5.12-0.20270101061924-7822121c72b7
	github.com/goceleris/probatorium v0.0.0-00010101000000-000000000000
)

require (
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)

replace github.com/goceleris/probatorium => ../..
