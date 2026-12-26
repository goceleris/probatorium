// This file only makes harshfinal/ a module of its own, so that `go vet ./...`, `go test ./...` and golangci-lint of the root module do not
// descend into harshfinal/F: the frozen test sources there (harsh-matrix/hmx) import celeris, which the root module does not require, and they
// are built inside the golang:1.27.4 container by harshfinal/build.sh against a checkout of celeris. Nothing here is built from this module, except supp/rule: a
// standard-library-only package whose unit test runs here (`go test ./supp/rule/`). supp/hmx and supp/e2e import celeris like F does, so `go vet ./...` in this directory
// is not expected to pass; the amended supp/hmx/k_test.go is compiled and vetted in the same container build.
module github.com/goceleris/probatorium/harshfinal

go 1.27.3
