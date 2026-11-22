package servers

import (
	"fmt"
	"strings"
)

// PG1511 COLUMNS (throwaway lane branch ab/pg1511-4col-*, not for merge; evidence CUT/PG1511-4COL-20261201.md).
//
// The #1511 pair as FOUR kinds of column in ONE run on one host, per loop engine <E>:
//
//	h   H  the #1511 head as it is (servers/celeris): accepted sockets off, driver sockets off (the defaults)
//	hd  HD the SAME servers/celeris binary with PROBATORIUM_CELERIS_DRIVER_BUSY_POLL_US=50 in the column's own env: the adapter sets SO_BUSY_POLL 50 us
//	        on the outbound Postgres sockets (servers/celeris/busypoll_probe_linux.go); the server's Config.SocketBusyPoll stays 0
//	x   X  celeris main X' as it is (servers/celeris_x: a copy of servers/celeris pinned at X')
//	v   V  v1.5.11 (servers/celeris_v1511, the frozen baseline module)
//
// A tag ending in 2 is a second column of the same kind (a twin: the same binary and env again); it is an A/A floor for that kind.
//
// Column name: celeris-<E>-z<layout>s<slot>-<tag>, e.g. celeris-epoll-h1-sync-zk6s3-hd. Names() sorts, so the slot digit IS the run order inside the
// engine's block (the z puts the block after the pair head's -v1511-b1 -v1511-b2 -vmain -wgomaxprocs arms, whose contiguity TestScreenArms pins); a queue
// selects ONE layout with the glob celeris-*-z<layout>s* (the base columns celeris-<E> and the pair head's arms do not match it and are not run). Only the loop-engine columns exist (no std-h1).
//
// The layouts are literal tables, so the order of every engine is readable here. Balance (asserted by TestPG1511Layouts):
//   - k4 k5 k6: the rows are the four rows of a Williams (balanced Latin) square over the BLOCKS of a kind (a twin is part of its block), and
//     rows 3 and 4 are the reverses of rows 1 and 2; each row is used by two engines. Over the 8 engines every kind has the same mean position, and
//     for every pair of kinds each order (a before b, b before a) occurs in exactly 4 engines, so the median over the engines is order-balanced;
//     NO SINGLE ENGINE's ratio is order-free.
//   - k8: one fixed palindrome h hd x v v2 x2 hd2 h2 for every engine: every kind has the same mean position (4.5) inside each engine.
var pg1511Engines = [8]string{
	"adaptive-auto+upg-async", "adaptive-h1-async", "epoll-auto+upg-async", "epoll-h1-async",
	"epoll-h1-sync", "iouring-auto+upg-async", "iouring-h1-async", "iouring-h1-sync",
}

// PG1511Layouts: layout -> the slot tags of each engine in pg1511Engines order.
var PG1511Layouts = map[string][8][]string{
	// k4: H HD X V, no twin (32 columns)
	"k4": {
		{"h", "hd", "v", "x"}, {"hd", "x", "h", "v"}, {"x", "v", "hd", "h"}, {"v", "h", "x", "hd"},
		{"h", "hd", "v", "x"}, {"hd", "x", "h", "v"}, {"x", "v", "hd", "h"}, {"v", "h", "x", "hd"},
	},
	// k5: k4 with a V twin (40 columns)
	"k5": {
		{"h", "hd", "v", "v2", "x"}, {"hd", "x", "h", "v", "v2"}, {"x", "v", "v2", "hd", "h"}, {"v", "v2", "h", "x", "hd"},
		{"h", "hd", "v", "v2", "x"}, {"hd", "x", "h", "v", "v2"}, {"x", "v", "v2", "hd", "h"}, {"v", "v2", "h", "x", "hd"},
	},
	// k6: k4 with an H twin and a V twin (48 columns)
	"k6": {
		{"h", "h2", "hd", "v", "v2", "x"}, {"hd", "x", "h", "h2", "v", "v2"}, {"x", "v", "v2", "hd", "h", "h2"}, {"v", "v2", "h", "h2", "x", "hd"},
		{"h", "h2", "hd", "v", "v2", "x"}, {"hd", "x", "h", "h2", "v", "v2"}, {"x", "v", "v2", "hd", "h", "h2"}, {"v", "v2", "h", "h2", "x", "hd"},
	},
	// k8: one palindrome for all engines, every kind twice (64 columns)
	"k8": {
		{"h", "hd", "x", "v", "v2", "x2", "hd2", "h2"}, {"h", "hd", "x", "v", "v2", "x2", "hd2", "h2"},
		{"h", "hd", "x", "v", "v2", "x2", "hd2", "h2"}, {"h", "hd", "x", "v", "v2", "x2", "hd2", "h2"},
		{"h", "hd", "x", "v", "v2", "x2", "hd2", "h2"}, {"h", "hd", "x", "v", "v2", "x2", "hd2", "h2"},
		{"h", "hd", "x", "v", "v2", "x2", "hd2", "h2"}, {"h", "hd", "x", "v", "v2", "x2", "hd2", "h2"},
	},
}

// PG1511XModule is the servers/<dir> module the x columns run from: a copy of servers/celeris with its go.mod pinned at X'.
const PG1511XModule = "servers/celeris_x"

// PG1511DriverEnv is the column env of the hd kind.
const PG1511DriverEnv = "PROBATORIUM_CELERIS_DRIVER_BUSY_POLL_US"

// PG1511Name is the column name of a slot.
func PG1511Name(engine, layout string, slot int, tag string) string {
	return fmt.Sprintf("celeris-%s-z%ss%d-%s", engine, layout, slot, tag)
}

// PG1511Kind is the kind of a tag (h, hd, x or v).
func PG1511Kind(tag string) string { return strings.TrimSuffix(tag, "2") }

func init() {
	for layout, rows := range PG1511Layouts {
		for ei, e := range pg1511Engines {
			n := "celeris-" + e
			a, ok := Registry[n]
			if !ok || a.Category != "celeris" || a.Framework != "celeris" || a.Baseline {
				panic("pg1511 arms: " + n + " is not a registered main celeris engine column")
			}
			for si, tag := range rows[ei] {
				c := a
				c.Name = PG1511Name(e, layout, si+1, tag)
				switch PG1511Kind(tag) {
				case "h":
				case "hd":
					c.SUTEnv = map[string]string{PG1511DriverEnv: "50"}
				case "x":
					c.Bin = GoBinary{ModuleDir: PG1511XModule}
				case "v":
					c.Framework = "celeris-baseline"
					c.FrameworkVersion = BaselineCelerisVersion
					c.Bin = GoBinary{ModuleDir: BaselineModule}
				default:
					panic("pg1511 arms: unknown tag " + tag)
				}
				if _, dup := Registry[c.Name]; dup {
					panic("pg1511 arms: duplicate column " + c.Name)
				}
				Registry[c.Name] = c
			}
		}
	}
}
