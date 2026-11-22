package main

import "testing"

// IDENTICAL file in servers/celeris and servers/celeris_v1511 (BP direct test readback helpers).

func TestBPBindArg(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "0.0.0.0:8080"},
		{[]string{"-engine", "epoll-h1-sync"}, "0.0.0.0:8080"},
		{[]string{"-bind", "0.0.0.0:9090", "-engine", "x"}, "0.0.0.0:9090"},
		{[]string{"--bind", "127.0.0.1:1"}, "127.0.0.1:1"},
		{[]string{"-bind=1.2.3.4:5"}, "1.2.3.4:5"},
		{[]string{"-engine", "x", "--bind=[::]:7"}, "[::]:7"},
		{[]string{"-bind"}, "0.0.0.0:8080"},
	} {
		if got := bpBindArg(c.args); got != c.want {
			t.Errorf("%v: got %q want %q", c.args, got, c.want)
		}
	}
}

func TestBPNetstatCounter(t *testing.T) {
	const text = "TcpExt: SyncookiesSent SyncookiesRecv BusyPollRxPackets TCPTimeouts\n" +
		"TcpExt: 1 2 407800 9\n" +
		"IpExt: InNoRoutes InBcastPkts\n" +
		"IpExt: 5 6\n"
	if v, ok := bpNetstatCounter(text, "TcpExt", "BusyPollRxPackets"); !ok || v != 407800 {
		t.Errorf("BusyPollRxPackets: %d %v", v, ok)
	}
	if v, ok := bpNetstatCounter(text, "IpExt", "InBcastPkts"); !ok || v != 6 {
		t.Errorf("InBcastPkts: %d %v", v, ok)
	}
	if _, ok := bpNetstatCounter(text, "TcpExt", "Nope"); ok {
		t.Error("absent name reported present")
	}
	if _, ok := bpNetstatCounter(text, "MPTcpExt", "BusyPollRxPackets"); ok {
		t.Error("absent group reported present")
	}
	if _, ok := bpNetstatCounter("", "TcpExt", "BusyPollRxPackets"); ok {
		t.Error("empty text reported present")
	}
}

func TestBPDriverTuneFromEnv(t *testing.T) {
	get := func(v string) func(string) string {
		return func(k string) string {
			if k == "PROBATORIUM_CELERIS_DRIVER_BUSY_POLL_US" {
				return v
			}
			return ""
		}
	}
	for _, c := range []struct {
		in   string
		want int
		bad  bool
	}{{"", 0, false}, {" 0 ", 0, false}, {"50", 50, false}, {"-1", 0, true}, {"x", 0, true}, {"1.5", 0, true}} {
		got, err := bpDriverTuneFromEnv(get(c.in))
		if (err != nil) != c.bad || got != c.want {
			t.Errorf("%q: got %d, %v; want %d bad=%v", c.in, got, err, c.want, c.bad)
		}
	}
}
