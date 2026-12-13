module github.com/goceleris/probatorium/servers/celeris

go 1.27.4

require (
	github.com/goceleris/celeris v1.5.12-0.20261213121706-f17b4a7321e0
	github.com/goceleris/probatorium v0.0.0-00010101000000-000000000000
)

require (
	golang.org/x/net v0.64.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)

replace github.com/goceleris/probatorium => ../..
