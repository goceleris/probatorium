module github.com/goceleris/probatorium/servers/celeris

go 1.27.4

require (
	github.com/goceleris/celeris v1.5.12-0.20261204123611-eeeef6c4f296
	github.com/goceleris/probatorium v0.0.0-00010101000000-000000000000
)

require (
	golang.org/x/net v0.62.0 // indirect
	golang.org/x/sys v0.49.0 // indirect
	golang.org/x/text v0.43.0 // indirect
)

replace github.com/goceleris/probatorium => ../..
