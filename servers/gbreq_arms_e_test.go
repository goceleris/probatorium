package servers

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestGBEColumns pins what ADDENDUM 4 says about the columns: registered, never framework "celeris", the engine's h1-async column, one variable (the column's own name), the role's
// module with the role's pin in its go.mod, sorted names, 30 columns on amd64 and 50 on arm64, and every arm in every position of its engine's rows (arm64) / in three different positions (amd64).
func TestGBEColumns(t *testing.T) {
	want := map[string]int{"amd64": 30, "arm64": 50}
	for arch, n := range want {
		cols := GBEColumns(arch)
		if len(cols) != n {
			t.Fatalf("%s: %d columns, want %d", arch, len(cols), n)
		}
		var names []string
		pos := map[string]map[string]map[int]bool{}
		for _, c := range cols {
			names = append(names, c.Name)
			a, ok := Registry[c.Name]
			if !ok || a.Framework == "celeris" || a.Engine != c.Engine || a.SUTEnv[GBEColumnEnv] != c.Name || len(a.SUTEnv) != 1 {
				t.Fatalf("%s: %v %+v", c.Name, ok, a)
			}
			r := GBERoles[c.Role]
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
			for i, role := range GBERows[arch][c.Window-1] {
				if role == c.Role {
					pos[c.Eng][c.Role][i] = true
				}
			}
		}
		for e, byRole := range pos {
			for role, p := range byRole {
				if len(p) != len(GBERows[arch]) {
					t.Fatalf("%s %s: arm %s sits in %d distinct positions, want %d", arch, e, role, len(p), len(GBERows[arch]))
				}
			}
		}
		if !sort.StringsAreSorted(names) {
			t.Fatalf("%s: names not in run order", arch)
		}
		for w, row := range GBERows[arch] {
			if len(row) != len(GBERoleList) {
				t.Fatalf("%s window %d: %d roles", arch, w+1, len(row))
			}
		}
	}
	for role, r := range GBERoles {
		if _, err := os.Stat(filepath.Join("..", filepath.FromSlash(r.Dir), "buildinfo.go")); err != nil {
			t.Fatalf("role %s: %v", role, err)
		}
	}
}

// TestGBEQueueFiles compares the queue files in GBE_QUEUE_DIR with the lane's own plan, byte for byte. It SKIPS when the variable is unset.
func TestGBEQueueFiles(t *testing.T) {
	dir := os.Getenv("GBE_QUEUE_DIR")
	if dir == "" {
		t.Skip("GBE_QUEUE_DIR not set")
	}
	n := 0
	for arch := range GBEHosts {
		p := filepath.Join(dir, "PAIRED-queue-"+GBELabel(arch)+".tsv")
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		want := GBEQueueLine(arch)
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
	t.Logf("%d queue files checked", n)
}
