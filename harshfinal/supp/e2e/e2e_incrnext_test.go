package hmx

// An offline end-to-end proof of the amended next-call check of the incr kind (harshfinal/supp/e2e/run.sh). It is NOT part of the test binaries: it is laid over
// the package by hand, in a scratch copy of a celeris tree, and does nothing unless HM_E2E=1.
//
// A fake Redis server (INCR, SET, GET, PING) sits behind the real kproxy, and a small client with a retry-on-a-new-connection loop stands in for the driver. The
// real runK runs the real close-after-completion kind (HM_KAFTER=1 HM_KAFTER_IMMEDIATE=1): the first INCR returns 101 and its connection is closed, the next call
// is a second INCR. Three behaviours of the stand-in:
//   good   the second INCR is executed on a fresh connection: it returns 102 and the key holds 102.   Amended rule: pass. Frozen check: WRONG (the defect).
//   stale  the server answers the second INCR with the first reply (101) and does not execute it.     Amended rule: FAIL. Frozen check: pass (the blindness).
//   ghost  the client hands 101 to the second call without sending anything.                          Amended rule: FAIL. Frozen check: pass (the blindness).
// TestKIncrNextE2E starts the child test below once per behaviour (the kind's globals are read from the environment at start) and judges its output.

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type e2eServer struct {
	ln      net.Listener
	mode    string
	mu      sync.Mutex
	vals    map[string]string
	nIncr   map[string]int
	lastRet map[string]string
}

func e2eStart(mode string) *e2eServer {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	s := &e2eServer{ln: ln, mode: mode, vals: map[string]string{}, nIncr: map[string]int{}, lastRet: map[string]string{}}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

func e2eReadCmd(br *bufio.Reader) ([]string, error) {
	line, err := br.ReadString('\n')
	if err != nil {
		return nil, err
	}
	n, _ := strconv.Atoi(strings.TrimSpace(line[1:]))
	args := make([]string, 0, n)
	for i := 0; i < n; i++ {
		l, err := br.ReadString('\n')
		if err != nil {
			return nil, err
		}
		sz, _ := strconv.Atoi(strings.TrimSpace(l[1:]))
		b := make([]byte, sz+2)
		if _, err := ioReadFull(br, b); err != nil {
			return nil, err
		}
		args = append(args, string(b[:sz]))
	}
	return args, nil
}

func ioReadFull(br *bufio.Reader, b []byte) (int, error) {
	n := 0
	for n < len(b) {
		m, err := br.Read(b[n:])
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

func (s *e2eServer) serve(c net.Conn) {
	defer func() { _ = c.Close() }()
	br := bufio.NewReader(c)
	for {
		a, err := e2eReadCmd(br)
		if err != nil || len(a) == 0 {
			return
		}
		var out string
		s.mu.Lock()
		switch strings.ToUpper(a[0]) {
		case "PING":
			out = "+PONG\r\n"
		case "SET":
			s.vals[a[1]], s.nIncr[a[1]] = a[2], 0
			out = "+OK\r\n"
		case "GET":
			if v, ok := s.vals[a[1]]; ok {
				out = fmt.Sprintf("$%d\r\n%s\r\n", len(v), v)
			} else {
				out = "$-1\r\n"
			}
		case "INCR":
			if s.mode == "stale" && s.nIncr[a[1]] >= 1 {
				out = ":" + s.lastRet[a[1]] + "\r\n" // the first reply again; the key is not incremented
			} else {
				n, _ := strconv.ParseInt(s.vals[a[1]], 10, 64)
				n++
				s.vals[a[1]] = strconv.FormatInt(n, 10)
				s.nIncr[a[1]]++
				s.lastRet[a[1]] = s.vals[a[1]]
				out = ":" + s.vals[a[1]] + "\r\n"
			}
		default:
			out = "-ERR unknown\r\n"
		}
		s.mu.Unlock()
		if _, err := c.Write([]byte(out)); err != nil {
			return
		}
	}
}

// e2eClient: one connection, redialled on any error (the retry of a driver); in ghost mode an INCR on a connection that was closed is answered from memory.
type e2eClient struct {
	mu    sync.Mutex // the control client is shared by the eight goroutines of the harness
	addr  string
	ghost bool
	c     net.Conn
	br    *bufio.Reader
	last  string
}

func (f *e2eClient) dead() bool {
	if f.c == nil {
		return true
	}
	_ = f.c.SetReadDeadline(time.Now().Add(2 * time.Millisecond))
	_, err := f.br.Peek(1)
	return err != nil && !strings.Contains(err.Error(), "timeout")
}

func (f *e2eClient) cmd(ctx context.Context, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ghost && args[0] == "INCR" && f.last != "" && f.dead() {
		return f.last, nil
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "*%d\r\n", len(args))
	for _, a := range args {
		fmt.Fprintf(&b, "$%d\r\n%s\r\n", len(a), a)
	}
	for ctx.Err() == nil {
		if f.c == nil {
			c, err := net.DialTimeout("tcp", f.addr, 200*time.Millisecond)
			if err != nil {
				time.Sleep(15 * time.Millisecond)
				continue
			}
			f.c, f.br = c, bufio.NewReader(c)
		}
		_ = f.c.SetDeadline(time.Now().Add(time.Second))
		if _, err := f.c.Write(b.Bytes()); err == nil {
			if line, err := f.br.ReadString('\n'); err == nil {
				line = strings.TrimRight(line, "\r\n")
				if line[0] == '$' {
					sz, _ := strconv.Atoi(line[1:])
					if sz < 0 {
						return "", nil
					}
					v := make([]byte, sz+2)
					if _, err := ioReadFull(f.br, v); err == nil {
						return string(v[:sz]), nil
					}
				} else {
					if args[0] == "INCR" {
						f.last = line[1:]
					}
					return line[1:], nil
				}
			}
		}
		_ = f.c.Close()
		f.c = nil
		time.Sleep(15 * time.Millisecond)
	}
	return "", ctx.Err()
}

func TestKIncrNextE2EChild(t *testing.T) {
	mode := os.Getenv("HM_E2E_CHILD")
	if mode == "" {
		t.Skip("started by TestKIncrNextE2E")
	}
	srv := e2eStart(mode)
	px, err := newKProxy(srv.ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	var cls [8]*e2eClient
	for g := range cls {
		cls[g] = &e2eClient{addr: px.addr(), ghost: mode == "ghost"}
	}
	ctl := &e2eClient{addr: srv.ln.Addr().String()}
	bg := context.Background()
	key := func(g int) string { return fmt.Sprintf("e2e-g%d", g) }
	kc := kcase{name: "incr", retriable: true, tag: func(g, it int) string { return key(g) + "n" },
		prep: func(g, it int) error { _, err := ctl.cmd(bg, "SET", key(g)+"n", "100"); return err },
		call: func(ctx context.Context, g, it int) kres {
			v, err := cls[g].cmd(ctx, "INCR", key(g)+"n")
			if err != nil {
				return kres{err: err}
			}
			n, _ := strconv.ParseInt(v, 10, 64)
			return kres{ok: true, val: n}
		},
		// the frozen verify, as in TestKRedis
		verify: func(g, it int, r kres) string {
			s, _ := ctl.cmd(bg, "GET", key(g)+"n")
			if r.val != int64(101) || s != "101" {
				return fmt.Sprintf("Incr returned %v, the key holds %q (want 101 / 101)", r.val, s)
			}
			return ""
		}}
	e2eSetPeek(&kc, func(g, it int) string { s, _ := ctl.cmd(bg, "GET", key(g)+"n"); return s })
	runK(t, "e2e-"+mode, px, []kcase{kc}, 3, func(g int) error { _, err := cls[g].cmd(bg, "PING"); return err })
}

func TestKIncrNextE2E(t *testing.T) {
	if os.Getenv("HM_E2E") != "1" {
		t.Skip("manual: harshfinal/supp/e2e/run.sh")
	}
	type want struct {
		fail    bool
		mention string
	}
	// what each checker must say about each behaviour
	table := map[string]want{"good": {false, "HMK next-call-ok:"}, "stale": {true, "STALE REPLY"}, "ghost": {true, "STALE REPLY"}}
	if e2eFrozen {
		table = map[string]want{"good": {true, "next-call]"}, "stale": {false, ""}, "ghost": {false, ""}}
	}
	for _, mode := range []string{"good", "stale", "ghost"} {
		t.Run(mode, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run", "^TestKIncrNextE2EChild$", "-test.count=1", "-test.v")
			cmd.Env = append(os.Environ(), "HM_E2E_CHILD="+mode, "HM_KAFTER=1", "HM_KAFTER_IMMEDIATE=1", "HM_KAFTER_MODE=recorded", "HM_DRIVER=k-redis", "HM_OUT="+os.TempDir(), "HM_CELL=e2e")
			out, err := cmd.CombinedOutput()
			w := table[mode]
			if (err != nil) != w.fail {
				t.Errorf("%s: the checker's verdict failed=%v, want failed=%v\n%s", mode, err != nil, w.fail, out)
			}
			if !strings.Contains(string(out), w.mention) {
				t.Errorf("%s: the output lacks %q\n%s", mode, w.mention, out)
			}
			for _, l := range strings.Split(string(out), "\n") {
				if strings.HasPrefix(l, "HMK ") {
					t.Logf("%s: %s", mode, l)
				}
			}
		})
	}
}
