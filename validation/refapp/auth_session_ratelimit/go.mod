module github.com/goceleris/probatorium/validation/refapp/auth_session_ratelimit

go 1.27.4

require (
	golang.org/x/net v0.65.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)

require (
	github.com/goceleris/celeris v1.5.12-0.20261226181206-96196bb0ef47
	github.com/goceleris/probatorium/validation/refapp/internal/debugvars v0.0.0
)

replace github.com/goceleris/probatorium/validation/refapp/internal/debugvars => ../internal/debugvars
