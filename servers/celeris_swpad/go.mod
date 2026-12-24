module github.com/goceleris/probatorium/servers/celeris

go 1.27.4

require (
	github.com/goceleris/celeris v1.5.12-0.20261224074417-3c34a4205c18
	github.com/goceleris/probatorium v0.0.0-00010101000000-000000000000
)

require (
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)

replace github.com/goceleris/probatorium => ../..
