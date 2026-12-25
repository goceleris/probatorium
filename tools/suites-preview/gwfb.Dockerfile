# Go and wrk for smallnest/go-web-framework-benchmark: the bench host has neither. Built with the legacy builder.
FROM golang:1.27.4-trixie
RUN apt-get -qq update && apt-get -qq install -y --no-install-recommends wrk procps curl >/dev/null
