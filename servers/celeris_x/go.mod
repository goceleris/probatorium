module github.com/goceleris/probatorium/servers/celeris_x

go 1.27.4

require (
	github.com/goceleris/celeris v1.5.12-0.20261201040841-f616585154c5
	github.com/goceleris/probatorium v0.0.0-00010101000000-000000000000
)

require (
	golang.org/x/net v0.62.0 // indirect
	golang.org/x/sys v0.49.0 // indirect
	golang.org/x/text v0.43.0 // indirect
)

replace github.com/goceleris/probatorium => ../..
