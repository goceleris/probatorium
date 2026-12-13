package servers

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestGBReqColumns pins what the declaration says about the columns: registered, never framework "celeris", the engine's h1-async column, one variable
// (the column's own name), the role's module with the role's pin in its go.mod, sorted names, every role in three different positions of its engine.
func TestGBReqColumns(t *testing.T) {
	for _, f := range GBReqForms {
		for arch := range GBReqHosts {
			cols := GBReqColumns(f, arch)
			if len(cols) != 3*2*len(f.Rows[0]) {
				t.Fatalf("form %s %s: %d columns", f.Key, arch, len(cols))
			}
			var names []string
			pos := map[string]map[string]map[int]bool{}
			for _, c := range cols {
				names = append(names, c.Name)
				a, ok := Registry[c.Name]
				if !ok || a.Framework == "celeris" || a.Engine != c.Engine || a.SUTEnv[GBReqColumnEnv] != c.Name || len(a.SUTEnv) != 1 {
					t.Fatalf("%s: %v %+v", c.Name, ok, a)
				}
				r := GBReqRoles[c.Role]
				if a.Bin.(GoBinary).ModuleDir != r.Dir || a.FrameworkVersion != r.Pin {
					t.Fatalf("%s: module %v pin %s, want %s %s", c.Name, a.Bin, a.FrameworkVersion, r.Dir, r.Pin)
				}
				gm, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(r.Dir), "go.mod")) // the test runs in servers/
				if err != nil || !strings.Contains(string(gm), "github.com/goceleris/celeris "+r.Pin+"\n") {
					t.Fatalf("%s: go.mod of %s does not pin celeris %s (%v)", c.Name, r.Dir, r.Pin, err)
				}
				if pos[c.Eng] == nil {
					pos[c.Eng] = map[string]map[int]bool{}
				}
				if pos[c.Eng][c.Role] == nil {
					pos[c.Eng][c.Role] = map[int]bool{}
				}
				for i, role := range f.Rows[c.Window-1] {
					if role == c.Role {
						pos[c.Eng][c.Role][i] = true
					}
				}
			}
			for e, byRole := range pos {
				for role, p := range byRole {
					if len(p) != 3 {
						t.Fatalf("form %s %s: %s arm %s sits in %d distinct positions, want 3", f.Key, e, arch, role, len(p))
					}
				}
			}
			if !sort.StringsAreSorted(names) {
				t.Fatalf("form %s %s: names not in run order", f.Key, arch)
			}
		}
	}
	for role, r := range GBReqRoles {
		if _, err := os.Stat(filepath.Join("..", filepath.FromSlash(r.Dir), "buildinfo.go")); err != nil {
			t.Fatalf("role %s: %v", role, err)
		}
	}
}

// TestGBReqQueueFiles compares the queue files in GBREQ_QUEUE_DIR with the lane's own plan, byte for byte. It SKIPS when the variable is unset.
func TestGBReqQueueFiles(t *testing.T) {
	dir := os.Getenv("GBREQ_QUEUE_DIR")
	if dir == "" {
		t.Skip("GBREQ_QUEUE_DIR not set")
	}
	n := 0
	for _, f := range GBReqForms {
		for arch := range GBReqHosts {
			p := filepath.Join(dir, "PAIRED-queue-"+GBReqLabel(f, arch)+".tsv")
			b, err := os.ReadFile(p)
			if err != nil {
				if f.Key == "3" {
					t.Fatal(err)
				}
				continue
			}
			want := GBReqQueueLine(f, arch)
			if string(b) != want {
				gh, gc, _ := strings.Cut(string(b), "cells=")
				wh, wc, _ := strings.Cut(want, "cells=")
				if gh != wh {
					t.Fatalf("%s: the head of the line differs: %q, want %q", p, gh, wh)
				}
				got := strings.Split(strings.TrimSuffix(gc, "\n"), ",")
				w := strings.Split(strings.TrimSuffix(wc, "\n"), ",")
				for i := range w {
					if i >= len(got) || got[i] != w[i] {
						t.Fatalf("%s: cell %d is %q, want %q", p, i, got[min(i, len(got)-1)], w[i])
					}
				}
				t.Fatalf("%s differs from the plan", p)
			}
			n++
		}
	}
	t.Logf("%d queue files checked", n)
}
