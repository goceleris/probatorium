package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/goceleris/probatorium/report"
)

// The run directories are downloaded artifacts: untrusted data. A composition
// that reads or copies something other than the files the run wrote is a wrong
// composition, so it is refused at load time (exit 64, nothing written):
//
//   - a symbolic link anywhere in what the composer reads or copies (the run
//     directory's own entries, raw/, the <TS>-bench-<host> directories and their
//     column directories), or between the given directory and the run directory
//     (os.ReadFile, os.Open and copyFile follow links, so a link would put a file
//     of another place into the published output);
//   - a name that becomes a path of the output or a path component of a lookup
//     (bench directory, SUT host, column directory, raw file) and is not a plain
//     name: "..", a name holding a separator, a backslash, a control character,
//     or one that does not start with a letter, digit or underscore.
//
// What the operator names on the command line is checked only as far as it is
// the run directory itself (a link there is refused; pass the real path): the
// path components above it, and the given directory when a run directory lies
// below it, are the operator's, not artifact content.
//
// The name check covers every entry directly under a bench directory and every
// entry of raw/, so a stray file such as .DS_Store stops the load; clear it or
// copy the run directory first.

// plainName is a name the composer may turn into a path: no separator, no "..".
var plainName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.+=@-]*$`)

func isPlainName(n string) bool { return plainName.MatchString(n) && !strings.Contains(n, "..") }

// checkInputTree walks the parts of run (and the path from top down to it) that
// the composer reads or copies, with Lstat, and returns one error naming every
// finding. top is the directory given on the command line; run is the directory
// that holds results.json.
func checkInputTree(top, run string) error {
	var bad []string
	add := func(format string, a ...any) { bad = append(bad, fmt.Sprintf(format, a...)) }
	link := func(p string) bool {
		st, err := os.Lstat(p)
		if err != nil {
			return false
		}
		if st.Mode()&fs.ModeSymlink != 0 {
			add("%s is a symbolic link", p)
			return true
		}
		return false
	}

	// the path between the given directory and the run directory
	if rel, err := filepath.Rel(top, run); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		p := top
		for _, el := range strings.Split(rel, string(filepath.Separator)) {
			p = filepath.Join(p, el)
			link(p)
			if !isPlainName(el) {
				add("%s: %q is not a plain directory name", p, el)
			}
		}
	}
	link(run)

	// every entry of the run directory itself (results.json, the sidecar,
	// bench-vars.json, COMPOSITION.json, raw, the bench directories ...)
	es, err := os.ReadDir(run)
	if err != nil {
		return err
	}
	var walk []string // directories the composer descends into
	for _, e := range es {
		p := filepath.Join(run, e.Name())
		if link(p) {
			continue
		}
		if e.IsDir() && (e.Name() == "raw" || strings.Contains(e.Name(), "-bench-")) {
			walk = append(walk, p)
			if strings.Contains(e.Name(), "-bench-") {
				host := e.Name()[strings.LastIndex(e.Name(), "-bench-")+len("-bench-"):]
				if !isPlainName(e.Name()) || !isPlainName(host) {
					add("%s: %q is not a plain bench directory name", p, e.Name())
				}
			}
		}
	}
	for _, w := range walk {
		isRaw := filepath.Base(w) == "raw"
		_ = filepath.WalkDir(w, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				add("%s: %v", p, err)
				return nil
			}
			if d.Type()&fs.ModeSymlink != 0 {
				add("%s is a symbolic link", p)
				return nil
			}
			// names that become output paths: raw/<file>, <bench>/<column>
			if rel, _ := filepath.Rel(w, p); rel != "." && (isRaw || !strings.Contains(rel, string(filepath.Separator))) && !isPlainName(d.Name()) {
				add("%s: %q is not a plain name", p, d.Name())
			}
			return nil
		})
	}
	if len(bad) > 0 {
		return fmt.Errorf("unsafe input under %s (nothing written): %s", top, strings.Join(bad, "; "))
	}
	return nil
}

var schemaRE = regexp.MustCompile(`^[0-9]+\.[0-9]+$`)

// schemaUnknown says why a document's schema_version is not one this checkout
// can compose ("" when it is known): not major.minor, or newer than the
// report package of the checkout (its fields would be silently dropped at
// decode, or the version would be published under a document this tool never
// saw). Older versions are known: the byte-for-byte round trip (R20) is what
// proves a document still fits the checkout.
func schemaUnknown(v string) string {
	if !schemaRE.MatchString(v) {
		return fmt.Sprintf("%q is not a major.minor schema version", v)
	}
	if !report.SchemaAtLeast(report.SchemaVersion, v) {
		return fmt.Sprintf("%q is newer than the %s of this checkout (compose from a checkout at the SHA that ran the dispatches)", v, report.SchemaVersion)
	}
	return ""
}

var versionRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

// checkCellPath validates the three components of the cell that Install
// writes: results/<version>/<date>/<arch>. version comes from the command
// line, date and arch from the composition.json file of the composed directory.
func checkCellPath(version, date, arch string) error {
	switch {
	case !versionRE.MatchString(version) || strings.Contains(version, ".."):
		return fmt.Errorf("--version %q is not a plain version name", version)
	case !dateRE.MatchString(date):
		return fmt.Errorf("composition.json publish_date %q is not yyyymmdd", date)
	case arch != "x86_64" && arch != "arm64":
		return fmt.Errorf("composition.json arch %q is neither x86_64 nor arm64", arch)
	}
	return nil
}

// parseBenchVars reads the bench-vars.json of the runner: a JSON object with the
// key "competitor_columns", an object whose values are objects. A truncated,
// empty, malformed or non-object file, a missing or mistyped key and a column
// that is not an object are errors; nothing is guessed.
func parseBenchVars(b []byte) (map[string]json.RawMessage, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil || top == nil {
		if err == nil {
			err = errors.New("not a JSON object")
		}
		return nil, fmt.Errorf("does not decode as an object: %v", err)
	}
	raw, ok := top["competitor_columns"]
	if !ok {
		return nil, errors.New(`the key "competitor_columns" is missing`)
	}
	var cols map[string]json.RawMessage
	if err := json.Unmarshal(raw, &cols); err != nil || cols == nil {
		return nil, errors.New(`"competitor_columns" is not an object`)
	}
	for name, v := range cols {
		var one map[string]json.RawMessage
		if err := json.Unmarshal(v, &one); err != nil || one == nil {
			return nil, fmt.Errorf("competitor_columns[%q] is not an object", name)
		}
	}
	return cols, nil
}
