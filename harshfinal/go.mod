// This file only makes harshfinal/ a module of its own, so that `go vet ./...`, `go test ./...` and golangci-lint of the root module do not
// descend into harshfinal/F: the frozen test sources there (harsh-matrix/hmx) import celeris, which the root module does not require, and they
// are built inside the golang:1.27.4 container by harshfinal/build.sh against a checkout of celeris. Nothing here is built from this module.
module github.com/goceleris/probatorium/harshfinal

go 1.27.3
