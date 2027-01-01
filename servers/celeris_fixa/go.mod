module github.com/goceleris/probatorium/servers/celeris_fixa

// PIN TO BE REPLACED by the fixed head pseudo-version (CTL control set, throwaway branch ab/ctl-20261231, not for merge).
// Until then this module builds the SAME celeris pin as servers/celeris. servers.CtlFixaVersion (servers/ctl_columns.go)
// must equal the celeris version of the require line below: TestCtlFixaPinMatchesTheRegistryVersion checks it.

go 1.27.4

require (
	github.com/goceleris/celeris v1.5.12-0.20261231143330-cec2fa8ea275
	github.com/goceleris/probatorium v0.0.0-00010101000000-000000000000
)

require (
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)

replace github.com/goceleris/probatorium => ../..
