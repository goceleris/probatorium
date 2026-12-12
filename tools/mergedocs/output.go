package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
)

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// WriteOutput writes the merged results directory. out must not exist or be
// an empty directory. The layout is what `mage Publish` consumes with
// PUBLISH_RESULTS=<out>/results.json:
//
//	results.json, timeseries.json.gz   the merged document and its sidecar
//	bench-vars.json                    union of competitor_columns
//	raw/d1-<f>.json, raw/d2-<f>.json   both dispatches' raw payloads
//	<TS>-bench-<host>/<RR>-<col>/      both dispatches' column dirs (the
//	                                   runner rollup results.json only), so the
//	                                   integrity audit sees both
//	COMPOSITION.json                   provenance + anchor drift + tie_margin
//	publish-extras/composition.json    the published part of COMPOSITION.json (+ twin.json
//	                                   with --twin=separate): `mergedocs install` puts them
//	                                   next to summary.json in the docs cell
//	twin-comparison.json, twin-rows.json  with --twin=separate
//
// The directory is built beside --out and moved into place by one rename, so a
// write that fails half way (full disk, a source file that vanished) leaves
// --out as it was (absent, or the empty directory it was): a results.json
// without its COMPOSITION.json is never left behind for a publish to pick up.
func WriteOutput(res *Result, out string) error {
	if err := checkOutPath(out); err != nil {
		return err
	}
	out = filepath.Clean(out)
	parent := filepath.Dir(out)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, ".mergedocs-"+filepath.Base(out)+"-")
	if err != nil {
		return err
	}
	stop := removeOnSignal(tmp)
	defer stop()
	if err := writeOutputInto(res, tmp); err != nil {
		_ = os.RemoveAll(tmp) // the composer's own scratch directory, never an input
		return err
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		_ = os.RemoveAll(tmp)
		return err
	}
	// os.Rename refuses to replace a directory, even an empty one. checkOutPath
	// saw nothing or an empty directory; look again right before, and use rmdir,
	// which cannot remove a file or a link and fails on a directory with content.
	st, serr := os.Lstat(out)
	existed := serr == nil
	if existed {
		if !st.IsDir() {
			_ = os.RemoveAll(tmp)
			return fmt.Errorf("--out %s is not a directory any more; nothing touched", out)
		}
		if err := syscall.Rmdir(out); err != nil {
			_ = os.RemoveAll(tmp)
			return fmt.Errorf("--out %s: %w; nothing touched", out, err)
		}
	}
	if err := os.Rename(tmp, out); err != nil {
		_ = os.RemoveAll(tmp)
		if existed {
			_ = os.Mkdir(out, 0o755) // give the operator back the empty directory
		}
		return err
	}
	return nil
}

// checkOutPath says whether out may receive a composition: it must not exist,
// or be an empty directory (a directory, not a link to one). Anything else (a
// regular file, a link, a directory with any content, a stale results.json of an
// earlier composition) is refused and left exactly as it is: the operator makes
// a fresh directory per composition, there is no override.
func checkOutPath(out string) error {
	st, err := os.Lstat(out)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("--out %s: %w (nothing touched)", out, err)
	}
	switch {
	case st.Mode()&fs.ModeSymlink != 0:
		return fmt.Errorf("--out %s is a symbolic link: it must not exist or be an empty directory (nothing touched)", out)
	case !st.IsDir():
		return fmt.Errorf("--out %s exists and is not a directory: it must not exist or be an empty directory (nothing touched)", out)
	}
	es, err := os.ReadDir(out)
	if err != nil {
		return fmt.Errorf("--out %s: %w (nothing touched)", out, err)
	}
	if len(es) > 0 {
		return fmt.Errorf("--out %s exists and is not empty (%d entries): it must not exist or be an empty directory; use a fresh directory (nothing touched)", out, len(es))
	}
	return nil
}

// exitFn is os.Exit; a test replaces it.
var exitFn = os.Exit

// removeOnSignal removes the scratch directory when the process gets SIGINT or
// SIGTERM during the write, then exits with 128+signal. The returned function
// stops the watcher. A SIGKILL cannot be caught and leaves .mergedocs-* beside
// --out (the composition is never at --out: remove that directory by hand).
func removeOnSignal(tmp string) func() {
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		select {
		case s := <-ch:
			_ = os.RemoveAll(tmp)
			code := 130
			if s == syscall.SIGTERM {
				code = 143
			}
			exitFn(code)
		case <-done:
		}
	}()
	return func() { signal.Stop(ch); close(done) }
}

// writeOutputInto writes the layout of WriteOutput into out, an existing empty directory.
func writeOutputInto(res *Result, out string) error {
	if err := os.WriteFile(filepath.Join(out, "results.json"), res.ResultsJSON, 0o644); err != nil {
		return err
	}
	if res.TS != nil {
		gz, err := res.TS.MarshalGzip()
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(out, "timeseries.json.gz"), gz, 0o644); err != nil {
			return err
		}
	}
	if res.BenchVars != nil {
		b, err := json.MarshalIndent(map[string]any{"competitor_columns": res.BenchVars}, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(out, "bench-vars.json"), b, 0o644); err != nil {
			return err
		}
	}
	for i, d := range []*Dispatch{res.C, res.P} {
		prefix := fmt.Sprintf("d%d-", i+1)
		if len(d.RawFiles) > 0 {
			if err := os.MkdirAll(filepath.Join(out, "raw"), 0o755); err != nil {
				return err
			}
		}
		for _, f := range d.RawFiles {
			if err := copyFile(filepath.Join(d.Dir, "raw", f), filepath.Join(out, "raw", prefix+f)); err != nil {
				return err
			}
		}
		for _, bd := range d.BenchDirs {
			for _, cd := range bd.Columns {
				dst := filepath.Join(out, bd.Name, cd.Name)
				if err := os.MkdirAll(dst, 0o755); err != nil {
					return err
				}
				if cd.HasRollup { // a column without its rollup stays without it: the audit must flag it
					if err := copyFile(cd.Rollup, filepath.Join(dst, "results.json")); err != nil {
						return err
					}
				}
			}
		}
	}
	if res.Twin != nil {
		if err := writeJSON(filepath.Join(out, "twin-comparison.json"), res.Twin.Comparison); err != nil {
			return err
		}
		if err := writeJSON(filepath.Join(out, "twin-rows.json"), res.Twin.Rows); err != nil {
			return err
		}
	}
	if err := writePublicExtras(res, filepath.Join(out, "publish-extras")); err != nil {
		return err
	}
	return writeJSON(filepath.Join(out, "COMPOSITION.json"), res.Comp)
}

func writeJSON(p string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, append(b, '\n'), 0o644)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	o, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(o, in); err != nil {
		_ = o.Close()
		return err
	}
	return o.Close()
}
