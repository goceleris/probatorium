package servers

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// ModuleBuildTags returns the `go build -tags` list of the Go competitor module whose directory is named module (the deploy-side name, e.g. "celeris_ygate"): the BuildTags of the registered
// GoBinary columns that run from it. GoBinary.BuildTags is documented as "appended to go build -tags verbatim"; mage Deploy builds ONE binary per module directory (the column's Bin is the
// directory's base name), so every column that runs from the module must agree on the tags: two columns of one module with different BuildTags are an error, because they would run the same
// binary. Columns whose tag list is empty and columns that carry tags may not share a module either (the empty list is "no tags" and the binary is one). A module no column names, or one whose
// columns carry no tags, returns nil: every competitor module of the grid builds exactly as it did before this function existed.
func ModuleBuildTags(module string) ([]string, error) {
	var tags []string
	seen := false
	var names []string
	for n := range Registry {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		gb, ok := Registry[n].Bin.(GoBinary)
		if !ok || filepath.Base(gb.ModuleDir) != module {
			continue
		}
		if seen && !slices.Equal(tags, gb.BuildTags) {
			return nil, fmt.Errorf("servers: module %q is run by columns with different BuildTags (%v and %v, column %s): one module builds one binary", module, tags, gb.BuildTags, n)
		}
		tags, seen = gb.BuildTags, true
	}
	for _, t := range tags {
		if t == "" || strings.ContainsAny(t, ", \t\n") {
			return nil, fmt.Errorf("servers: module %q has the invalid build tag %q", module, t)
		}
	}
	return slices.Clone(tags), nil
}
