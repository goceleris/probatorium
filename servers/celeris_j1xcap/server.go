// Command celeris serves the probatorium contract endpoints with the
// celeris HTTP engine. Four runtime configurations are exposed via
// -engine, matching the cell-columns the probatorium matrix
// distinguishes:
//
//   - iouring-h1-async        — celeris.IOUring + Protocol=HTTP1 + AsyncHandlers
//   - iouring-auto+upg-async  — celeris.IOUring + Protocol=Auto    + AsyncHandlers
//     (Auto includes implicit H1→H2C upgrade)
//   - epoll-h1-sync           — celeris.Epoll   + Protocol=HTTP1   + AsyncHandlers=false
//   - std-h1                  — celeris.Std     + Protocol=HTTP1   + AsyncHandlers=false
//
// The handler set mirrors servers/common.Endpoints; static-body cells
// write the pre-baked bytes via Context.Blob/String, /users/:id echoes
// the path param, /upload drains the body and replies "OK".
//
// Version policy: go.mod pins the celeris milestone/v1.5.0 branch by
// pseudo-version (the v1.4.15 release carries an io_uring heap-corruption
// bug class fixed only on that branch). Return to the always-latest
// release policy — re-running `go mod tidy` against the latest tag —
// once v1.5.0 ships.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/goceleris/celeris"

	"github.com/goceleris/probatorium/servers/common"
)

// stallRoutes is the watchdog (stallwatch.go); nil (tests) leaves every handler as it is.
var stallRoutes *stallWatch

// engineSpec is the celeris-side knob set selected by -engine.
type engineSpec struct {
	engineType celeris.EngineType
	protocol   celeris.Protocol
	async      bool
}

// engineSpecs maps every probatorium cell-column name to its celeris
// runtime config. Adding a column means a new entry here AND a sister
// entry in the registry's Adapter map.
var engineSpecs = map[string]engineSpec{
	"iouring-h1-async": {
		engineType: celeris.IOUring,
		protocol:   celeris.HTTP1,
		async:      true,
	},
	"iouring-auto+upg-async": {
		engineType: celeris.IOUring,
		// Auto exposes both H1 and H2C; the engine accepts the H1→H2C
		// Upgrade handshake implicitly when Protocol=Auto.
		protocol: celeris.Auto,
		async:    true,
	},
	"epoll-h1-sync": {
		engineType: celeris.Epoll,
		protocol:   celeris.HTTP1,
		async:      false,
	},
	"std-h1": {
		engineType: celeris.Std,
		protocol:   celeris.HTTP1,
		async:      false,
	},
	// Adaptive meta-engine (the v1.5.x focus): starts epoll, promotes new
	// conns to io_uring under sustained load. h1 + auto(h2c) variants.
	"adaptive-h1-async": {
		engineType: celeris.Adaptive,
		protocol:   celeris.HTTP1,
		async:      true,
	},
	"adaptive-auto+upg-async": {
		engineType: celeris.Adaptive,
		protocol:   celeris.Auto,
		async:      true,
	},
	// Engine × sync/async grid completers so the matrix can isolate the
	// sync-vs-async axis on a fixed engine (and h2c on epoll, which the
	// original 4 columns could not express).
	"epoll-h1-async": {
		engineType: celeris.Epoll,
		protocol:   celeris.HTTP1,
		async:      true,
	},
	"epoll-auto+upg-async": {
		engineType: celeris.Epoll,
		protocol:   celeris.Auto,
		async:      true,
	},
	"iouring-h1-sync": {
		engineType: celeris.IOUring,
		protocol:   celeris.HTTP1,
		async:      false,
	},
}

func main() {
	// JOB 2 cause lane (sutknob.go): PROBATORIUM_SUT_CPUS applied to every thread before anything else runs; logs SUTKNOB at=start.
	sutKnobStart(os.Getenv)
	bind := flag.String("bind", "0.0.0.0:8080", "address:port to listen on")
	engineName := flag.String("engine", "iouring-h1-async", "runtime engine (see source for the canonical 4)")
	flag.Parse()

	spec, ok := engineSpecs[*engineName]
	if !ok {
		log.Fatalf("celeris: unknown -engine %q", *engineName)
	}

	// gc-option:begin
	// Opt-in GC target (celeris#756): unset/0 leaves the library, and so the
	// process, exactly as before; see gcpercent.go. Absent from
	// servers/celeris_v1511 (v1.5.11 has no Config.GCPercent): the drift guard
	// in servers/baseline_test.go strips these blocks and checks the fork has none.
	gcPercent, err := gcPercentFromEnv(os.Getenv)
	if err != nil {
		log.Fatalf("celeris: %v", err)
	}
	// Opt-in loop count (celeris#1301 A/B, same block: see workers_env.go): unset leaves Config.Workers
	// 0, the library default, so the process is exactly as before.
	workers, err := workersFromEnv(os.Getenv)
	if err != nil {
		log.Fatalf("celeris: %v", err)
	}
	// Opt-in SO_BUSY_POLL (celeris#1227, PROF2 lane Bp column, see busypoll_env.go): unset leaves
	// Config.SocketBusyPoll 0, the library default (off), so the process is exactly as before.
	busyPoll, err := busyPollFromEnv(os.Getenv)
	if err != nil {
		log.Fatalf("celeris: %v", err)
	}
	log.Printf("celeris: Config.SocketBusyPoll=%v (%s=%q)", busyPoll, busyPollEnv, os.Getenv(busyPollEnv))
	// gc-option:end
	srv := celeris.New(celeris.Config{
		Addr:            *bind,
		Engine:          spec.engineType,
		Protocol:        spec.protocol,
		AsyncHandlers:   spec.async,
		ReadTimeout:     30 * time.Second,
		WriteTimeout:    30 * time.Second,
		IdleTimeout:     120 * time.Second,
		ShutdownTimeout: 10 * time.Second,
		// Job 1 gate lane (debugstart.go): nil (the library default) unless PROBATORIUM_CELERIS_DEBUG_START=1.
		Logger: debugStartLogger(os.Getenv),
		// gc-option:begin
		GCPercent: gcPercent,
		Workers:   workers,
		// SocketBusyPoll is the one Config field the PROF2 lane moves (the Bp column only, via the column's SUTEnv; every other column leaves it 0).
		SocketBusyPoll: busyPoll,
		// gc-option:end
	})
	// stallwatch: arm the J1CTLH2CAP watchdog before the routes are registered, so each handler is wrapped (stallwatch.go).
	stallRoutes = startStallWatch(srv, os.Getenv)
	registerRoutes(srv)

	// lifetime bounds background goroutines owned by the chain middleware
	// (ratelimit's eviction sweeper); cancelled on shutdown so repeat
	// adapter processes don't leak goroutines.
	lifetime, cancelLifetime := context.WithCancel(context.Background())
	defer cancelLifetime()

	// Phase-2 routes: driver-backed (/db, /cache, /mc, /session), the four
	// middleware chains (/chain/<stack>/{json,upload}), and the streaming
	// surface (WS /ws, SSE /events). The streaming Hub/Broker background loops
	// are bounded by lifetime so repeat cells don't leak goroutines.
	clients := mountDriverHandlers(srv)
	mountChainHandlers(srv, lifetime)
	streaming := mountStreamingHandlers(srv, lifetime)

	// The observer's /debug/vars, on a side listener (debugvars.go).
	_, stopDebugVars := startDebugVars(srv)

	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT)
		<-sig
		log.Printf("celeris: signal received, shutting down")
		// JOB 2 cause lane: every thread's mask and GOMAXPROCS at the end of the column (reads only).
		sutKnobCheck("shutdown")
		// stallwatch: the events and captured counts, one line
		stallRoutes.Summary()
		profileStop() // cpuprofile.go: ends the window (counters, CPU profile) when PROBATORIUM_CELERIS_COUNTERS=1 or _CPUPROFILE=1, else returns at once
		stopDebugVars()
		cancelLifetime()
		streaming.close()
		clients.close()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	sutKnobAfterStart() // JOB 2 cause lane: SUTKNOB at=after-start, 5 s after Start (reads only)
	if err := srv.Start(); err != nil {
		log.Fatalf("celeris: start: %v", err)
	}
}

func registerRoutes(srv *celeris.Server) {
	reg := stallRegistrar{srv} // stallwatch: the eight routes below register through the completion stamp (stallwatch.go)
	reg.GET("/", func(c *celeris.Context) error {
		return c.String(200, "Hello, World!")
	})
	reg.GET("/json", func(c *celeris.Context) error {
		return c.Blob(200, "application/json", []byte(`{"message":"Hello, World!"}`))
	})
	reg.GET("/json-1k", func(c *celeris.Context) error {
		return c.Blob(200, "application/json", common.JSON1KPayload())
	})
	reg.GET("/json-8k", func(c *celeris.Context) error {
		return c.Blob(200, "application/json", common.JSON8KPayload())
	})
	reg.GET("/json-16k", func(c *celeris.Context) error {
		return c.Blob(200, "application/json", common.JSON16KPayload())
	})
	reg.GET("/json-64k", func(c *celeris.Context) error {
		return c.Blob(200, "application/json", common.JSON64KPayload())
	})
	reg.GET("/users/:id", func(c *celeris.Context) error {
		id := c.Param("id")
		return c.String(200, "User ID: %s", id)
	})
	reg.POST("/upload", func(c *celeris.Context) error {
		_ = c.Body()
		return c.String(200, "OK")
	})
}
