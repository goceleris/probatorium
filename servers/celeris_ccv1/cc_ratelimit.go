package main

import (
	"log"
	"os"
	"strconv"

	"github.com/goceleris/celeris"
)

// Chain-cell rate-limit-key run (throwaway branch ab/chaincount-*, not for
// merge). ccRateKey nil is the version's default key; the -rlpeer engine value
// sets the peer address:port. ccRPS and ccBurst are the bench's 1,000,000 unless
// the validity step sets CC_VALIDITY_BURST (never set on the cluster).
var (
	ccRateKey func(*celeris.Context) string
	ccRPS     float64 = 1_000_000
	ccBurst           = 1_000_000
)

func ccSetup(engine string, peer bool) {
	key := "default"
	if peer {
		ccRateKey = func(c *celeris.Context) string { return c.RemoteAddr() }
		key = "remote-addr"
	}
	if n, err := strconv.Atoi(os.Getenv("CC_VALIDITY_BURST")); err == nil && n > 0 {
		ccRPS, ccBurst = 0.001, n
	}
	log.Printf("celeris: chaincount engine=%s ratelimit_key=%s burst=%d", engine, key, ccBurst)
}
