package main

// Lane ITM98-COST (21 Dec 2026), throwaway lane branch, not for main. The resident clients of the cost gate's added cell (b): long-lived connections that stay busy while a
// light phase runs. They live in the RUNNER process (the only process the playbook starts), are opened OpenAfter into the cell that carries the scenarios.ResidentSpec (after the
// up switch of the server's adaptive engine) and are closed when a scenario that ClosesResidents ends. residents.json in the column's output directory records the open time,
// the events per second and the failures; the reader checks that they opened after the up switch and kept receiving events through the light phase.

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/http2"

	"github.com/goceleris/probatorium/scenarios"
)

type residentManager struct {
	mu        sync.Mutex
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	openedAt  time.Time
	sse, h2c  int
	openedSSE int
	openedH2C int
	early     int
	errs      []string
	events    map[string]map[int64]int64 // per type (sse, h2c): events per second
	active    bool
}

var residents = &residentManager{}

func (m *residentManager) note(err string) {
	m.mu.Lock()
	if len(m.errs) < 20 {
		m.errs = append(m.errs, err)
	}
	m.mu.Unlock()
}

func (m *residentManager) count(typ string, n int64) {
	m.mu.Lock()
	m.events[typ][time.Now().Unix()] += n
	m.mu.Unlock()
}

// start schedules the opening of the residents spec.OpenAfter from now; target is the base URL of the SUT. A second start while residents are active is ignored.
func (m *residentManager) start(parent context.Context, target string, spec *scenarios.ResidentSpec) {
	m.mu.Lock()
	if m.active || spec == nil {
		m.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parent)
	m.cancel, m.active = cancel, true
	m.sse, m.h2c = spec.SSE, spec.H2C
	m.events = map[string]map[int64]int64{"sse": {}, "h2c": {}}
	m.mu.Unlock()
	u, err := url.Parse(target)
	if err != nil {
		m.note("target: " + err.Error())
		return
	}
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		select {
		case <-time.After(spec.OpenAfter):
		case <-ctx.Done():
			return
		}
		m.mu.Lock()
		m.openedAt = time.Now().UTC()
		m.mu.Unlock()
		for i := 0; i < spec.SSE; i++ {
			m.wg.Add(1)
			go m.sseResident(ctx, u.Host)
		}
		for i := 0; i < spec.H2C; i++ {
			m.wg.Add(1)
			go m.h2cResident(ctx, u.Host)
		}
	}()
}

// scan counts the "data:" lines of an SSE body until it ends or ctx is done.
func (m *residentManager) scan(ctx context.Context, typ string, r *bufio.Reader) error {
	for {
		line, err := r.ReadString('\n')
		if strings.HasPrefix(line, "data:") {
			m.count(typ, 1)
		}
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
}

func (m *residentManager) sseResident(ctx context.Context, host string) {
	defer m.wg.Done()
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", host)
	if err != nil {
		m.note("sse dial: " + err.Error())
		return
	}
	defer c.Close()
	go func() { <-ctx.Done(); _ = c.SetDeadline(time.Now()) }()
	if _, err := fmt.Fprintf(c, "GET /events HTTP/1.1\r\nHost: %s\r\nAccept: text/event-stream\r\n\r\n", host); err != nil {
		m.note("sse write: " + err.Error())
		return
	}
	br := bufio.NewReaderSize(c, 64<<10)
	st, err := br.ReadString('\n')
	if err != nil || !strings.Contains(st, " 200") {
		m.note("sse status: " + strings.TrimSpace(st) + " " + fmt.Sprint(err))
		return
	}
	m.mu.Lock()
	m.openedSSE++
	m.mu.Unlock()
	if err := m.scan(ctx, "sse", br); ctx.Err() == nil {
		m.mu.Lock()
		m.early++
		m.mu.Unlock()
		m.note("sse closed early: " + fmt.Sprint(err))
	}
}

// h2cResident keeps one h2c prior-knowledge connection busy with a GET / every 10 ms (the bench server refuses SSE over HTTP/2 on /events, found by the diagnostic
// container of the lane: DECLARATION-ITM98COST-v2-20261221.md item 2), counting every answered request as one event. A request that fails while the lane runs is an early close of the connection.
func (m *residentManager) h2cResident(ctx context.Context, host string) {
	defer m.wg.Done()
	tr := &http2.Transport{AllowHTTP: true, DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}}
	defer tr.CloseIdleConnections()
	cl := &http.Client{Transport: tr, Timeout: 3 * time.Second}
	get := func() error {
		rq, _ := http.NewRequestWithContext(ctx, "GET", "http://"+host+"/", nil)
		r, err := cl.Do(rq)
		if err != nil {
			return err
		}
		defer r.Body.Close()
		if r.StatusCode != 200 {
			return fmt.Errorf("status %d proto %s", r.StatusCode, r.Proto)
		}
		_, _ = bufio.NewReader(r.Body).Discard(1 << 20)
		return nil
	}
	if err := get(); err != nil {
		m.note("h2c first request: " + err.Error())
		return
	}
	m.mu.Lock()
	m.openedH2C++
	m.mu.Unlock()
	tk := time.NewTicker(10 * time.Millisecond)
	defer tk.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
			if err := get(); err != nil {
				if ctx.Err() == nil {
					m.mu.Lock()
					m.early++
					m.mu.Unlock()
					m.note("h2c request failed: " + err.Error())
					return
				}
				return
			}
			m.count("h2c", 1)
		}
	}
}

// stopAndWrite closes the residents and writes <dir>/residents.json.
func (m *residentManager) stopAndWrite(dir string) {
	m.mu.Lock()
	if !m.active {
		m.mu.Unlock()
		return
	}
	cancel := m.cancel
	m.mu.Unlock()
	cancel()
	m.wg.Wait()
	m.mu.Lock()
	defer m.mu.Unlock()
	evOf := func(typ string) map[string]int64 {
		ev := map[string]int64{}
		for k, v := range m.events[typ] {
			ev[strconv.FormatInt(k, 10)] = v
		}
		return ev
	}
	rec := map[string]any{
		"sse": m.sse, "h2c": m.h2c, "opened_sse": m.openedSSE, "opened_h2c": m.openedH2C, "early_closes": m.early,
		"errors": m.errs, "events_sse_per_sec": evOf("sse"), "events_h2c_per_sec": evOf("h2c"), "closed_at": time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	}
	if !m.openedAt.IsZero() {
		rec["opened_at"] = m.openedAt.Format("2006-01-02T15:04:05.000Z")
	}
	b, _ := json.MarshalIndent(rec, "", " ")
	if err := os.WriteFile(filepath.Join(dir, "residents.json"), b, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "  residents.json: %v\n", err)
	}
	fmt.Fprintf(os.Stderr, "  residents: opened sse=%d h2c=%d early=%d errors=%d\n", m.openedSSE, m.openedH2C, m.early, len(m.errs))
	m.active = false
}
