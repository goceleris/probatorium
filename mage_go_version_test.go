//go:build mage

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// With GO_VERSION_RECORD set, every binary crossCompileGoBinary builds adds one
// "<file name>: <go version>" line to the record: the lines the tiers upload as
// results/go-version.txt. Unset, nothing is written.
func TestCrossCompileRecordsTheGoVersion(t *testing.T) {
	mod := t.TempDir()
	for name, src := range map[string]string{
		"go.mod":  "module gvfixture\n\ngo 1.24\n",
		"main.go": "package main\n\nfunc main() {}\n",
	} {
		if err := os.WriteFile(filepath.Join(mod, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	goversion := exec.Command("go", "env", "GOVERSION")
	goversion.Dir = mod
	out, err := goversion.Output()
	if err != nil {
		t.Fatal(err)
	}
	want := strings.TrimSpace(string(out))

	bin := t.TempDir()
	record := filepath.Join(t.TempDir(), "go-version.record")
	t.Setenv("GO_VERSION_RECORD", record)
	for _, arch := range []string{"amd64", "arm64"} {
		if err := crossCompileGoBinary(mod, ".", filepath.Join(bin, "competitor-x-"+arch), arch); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	wantRecord := "competitor-x-amd64: " + want + "\ncompetitor-x-arm64: " + want + "\n"
	if string(got) != wantRecord {
		t.Fatalf("record = %q, want %q", got, wantRecord)
	}

	t.Setenv("GO_VERSION_RECORD", "")
	if err := crossCompileGoBinary(mod, ".", filepath.Join(bin, "competitor-y-amd64"), "amd64"); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(record)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != wantRecord {
		t.Fatalf("record changed with GO_VERSION_RECORD unset: %q", after)
	}
}
