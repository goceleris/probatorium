module github.com/goceleris/probatorium/servers/celeris

go 1.27.5

require (
	github.com/goceleris/celeris v1.5.12-0.20261211193834-c36666172969
	github.com/goceleris/probatorium v0.0.0-00010101000000-000000000000
)

require (
	golang.org/x/net v0.64.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
)

replace github.com/goceleris/probatorium => ../..
