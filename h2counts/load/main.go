// Command load sends a fixed number of GET requests over a fixed number of
// connections, one request in flight per connection, as HTTP/1.1 keep-alive or
// HTTP/2 with prior knowledge (throwaway branch, not for merge).
//
// It sends -warmup requests, prints "SAMPLE ..." and "READY", waits for a line
// on stdin, sends -n requests, prints "DONE ...", waits for another line.
package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

var body = []byte("blob-body-13b")

type client interface {
	// roundTrip does one request and returns the response bytes read and a
	// description of the response.
	roundTrip() (int, string, error)
}

type h1 struct {
	c   net.Conn
	req []byte
	buf []byte
}

func (h *h1) roundTrip() (int, string, error) {
	if _, err := h.c.Write(h.req); err != nil {
		return 0, "", err
	}
	n := 0
	for {
		m, err := h.c.Read(h.buf[n:])
		if err != nil {
			return 0, "", err
		}
		n += m
		if bytes.HasSuffix(h.buf[:n], body) {
			if !bytes.HasPrefix(h.buf[:n], []byte("HTTP/1.1 200")) {
				return 0, "", fmt.Errorf("bad response %q", h.buf[:n])
			}
			return n, strconv.Quote(string(h.buf[:n])), nil
		}
	}
}

const (
	frameData         = 0x0
	frameHeaders      = 0x1
	frameRSTStream    = 0x3
	frameSettings     = 0x4
	framePing         = 0x6
	frameGoAway       = 0x7
	frameWindowUpdate = 0x8
	flagEndStream     = 0x1
	flagAck           = 0x1
	flagEndHeaders    = 0x4
)

type h2 struct {
	c        net.Conn
	r        *bufio.Reader
	block    []byte // the request's header block, the same for every stream
	next     uint32
	consumed int // DATA bytes not yet given back to the connection window
	out      []byte
}

func frame(dst []byte, typ, flags byte, stream uint32, payload []byte) []byte {
	l := len(payload)
	dst = append(dst, byte(l>>16), byte(l>>8), byte(l), typ, flags)
	dst = binary.BigEndian.AppendUint32(dst, stream)
	return append(dst, payload...)
}

func (h *h2) read() (typ, flags byte, stream uint32, payload []byte, err error) {
	var hdr [9]byte
	if _, err = io.ReadFull(h.r, hdr[:]); err != nil {
		return
	}
	payload = make([]byte, int(hdr[0])<<16|int(hdr[1])<<8|int(hdr[2]))
	_, err = io.ReadFull(h.r, payload)
	return hdr[3], hdr[4], binary.BigEndian.Uint32(hdr[5:]) & 0x7fffffff, payload, err
}

func newH2(c net.Conn, host, path string) (*h2, error) {
	// :method GET, :scheme http, then :path and :authority as literals
	// without indexing.
	b := []byte{0x82, 0x86, 0x04, byte(len(path))}
	b = append(b, path...)
	b = append(b, 0x01, byte(len(host)))
	b = append(b, host...)
	h := &h2{c: c, r: bufio.NewReader(c), block: b, next: 1}
	out := append([]byte("PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n"), frame(nil, frameSettings, 0, 0, nil)...)
	_, err := c.Write(out)
	return h, err
}

func (h *h2) roundTrip() (int, string, error) {
	id := h.next
	h.next += 2
	h.out = frame(h.out[:0], frameHeaders, flagEndStream|flagEndHeaders, id, h.block)
	if h.consumed > 16<<10 {
		h.out = frame(h.out, frameWindowUpdate, 0, 0, binary.BigEndian.AppendUint32(nil, uint32(h.consumed)))
		h.consumed = 0
	}
	if _, err := h.c.Write(h.out); err != nil {
		return 0, "", err
	}
	n, hlen := 0, 0
	var data []byte
	for {
		typ, flags, stream, p, err := h.read()
		if err != nil {
			return 0, "", err
		}
		n += 9 + len(p)
		switch typ {
		case frameSettings:
			if flags&flagAck == 0 {
				if _, err := h.c.Write(frame(nil, frameSettings, flagAck, 0, nil)); err != nil {
					return 0, "", err
				}
			}
			continue
		case framePing:
			if flags&flagAck == 0 {
				if _, err := h.c.Write(frame(nil, framePing, flagAck, 0, p)); err != nil {
					return 0, "", err
				}
			}
			continue
		case frameGoAway, frameRSTStream:
			return 0, "", fmt.Errorf("frame type %d: %x", typ, p)
		}
		if stream != id {
			continue
		}
		switch typ {
		case frameHeaders:
			hlen += len(p)
		case frameData:
			h.consumed += len(p)
			data = append(data, p...)
		}
		if flags&flagEndStream != 0 {
			if !bytes.Equal(data, body) {
				return 0, "", fmt.Errorf("bad body %q (header block %d)", data, hlen)
			}
			return n, fmt.Sprintf("h2 header block %d bytes, data %d bytes", hlen, len(data)), nil
		}
	}
}

func run(cs []client, total int64) (reqs, got int64) {
	var next, done, in atomic.Int64
	var wg sync.WaitGroup
	for _, c := range cs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for next.Add(1) <= total {
				n, _, err := c.roundTrip()
				if err != nil {
					log.Fatalf("round trip: %v", err)
				}
				done.Add(1)
				in.Add(int64(n))
			}
		}()
	}
	wg.Wait()
	return done.Load(), in.Load()
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "server address")
	path := flag.String("path", "/b0", "path")
	proto := flag.String("proto", "h1", "h1 or h2")
	nconns := flag.Int("conns", 8, "connections")
	warmup := flag.Int("warmup", 1000, "warm-up requests")
	n := flag.Int("n", 6000, "measured requests")
	flag.Parse()

	cs := make([]client, *nconns)
	for i := range cs {
		c, err := net.DialTimeout("tcp", *addr, 30*time.Second)
		if err != nil {
			log.Fatalf("dial: %v", err)
		}
		_ = c.SetDeadline(time.Now().Add(5 * time.Minute))
		switch *proto {
		case "h1":
			req := []byte("GET " + *path + " HTTP/1.1\r\nHost: " + *addr + "\r\n\r\n")
			cs[i] = &h1{c: c, req: req, buf: make([]byte, 4096)}
		case "h2":
			h, err := newH2(c, *addr, *path)
			if err != nil {
				log.Fatalf("h2: %v", err)
			}
			cs[i] = h
		default:
			log.Fatalf("unknown -proto %q", *proto)
		}
	}
	run(cs, int64(*warmup))
	_, sample, err := cs[0].roundTrip()
	if err != nil {
		log.Fatalf("sample: %v", err)
	}
	fmt.Println("SAMPLE " + sample)

	in := bufio.NewReader(os.Stdin)
	time.Sleep(200 * time.Millisecond)
	fmt.Println("READY")
	if _, err := in.ReadString('\n'); err != nil {
		log.Fatal(err)
	}
	reqs, got := run(cs, int64(*n))
	time.Sleep(200 * time.Millisecond)
	fmt.Printf("DONE reqs=%d bytes=%d\n", reqs, got)
	_, _ = in.ReadString('\n')
}
