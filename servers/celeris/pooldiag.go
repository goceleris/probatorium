package main

import (
	"log"
	"os"
	"time"
)

// PDRV1611 lane (throwaway branch ab/pdrv1611-*, not for merge): the driver pools' open connections and the process's sockets, sampled every
// 100 ms. The running peaks are logged every 5 s, so the last POOLDIAG line of a column's server.log holds its peaks. Caps: Postgres Pool 16,
// Redis 16, memcached mcMaxOpen. Identical in every servers/celeris* module of the lane.
func startPoolDiag(c *driverClients) {
	go func() {
		pgMax, rdMax, mcMax, sockMax := -1, -1, -1, -1
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		last := time.Now()
		for range tick.C {
			pg, rd, mc := -1, -1, -1
			if c.pg != nil {
				pg = c.pg.Stats().Open
			}
			if c.redis != nil {
				rd = c.redis.Stats().Open
			}
			if c.mc != nil {
				mc = c.mc.PoolStats().Open
			}
			s := poolDiagSockets()
			pgMax, rdMax, mcMax, sockMax = max(pgMax, pg), max(rdMax, rd), max(mcMax, mc), max(sockMax, s)
			if time.Since(last) >= 5*time.Second {
				last = time.Now()
				log.Printf("POOLDIAG pg_open=%d pg_open_max=%d redis_open=%d redis_open_max=%d mc_open=%d mc_open_max=%d sockets=%d sockets_max=%d caps pg=16 redis=16 mc=%d",
					pg, pgMax, rd, rdMax, mc, mcMax, s, sockMax, mcMaxOpen)
			}
		}
	}()
}

// poolDiagSockets counts the process's open socket descriptors (Linux /proc; -1 elsewhere).
func poolDiagSockets() int {
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return -1
	}
	n := 0
	for _, e := range ents {
		if l, err := os.Readlink("/proc/self/fd/" + e.Name()); err == nil && len(l) > 7 && l[:7] == "socket:" {
			n++
		}
	}
	return n
}
