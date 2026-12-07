package servers

import (
	"slices"
	"testing"
)

func TestModuleBuildTags(t *testing.T) {
	// no tagged column in the grid: nothing changes for any module that exists today
	for _, n := range Names() {
		gb, ok := Registry[n].Bin.(GoBinary)
		if !ok || len(gb.BuildTags) != 0 {
			continue
		}
		got, err := ModuleBuildTags(gb.ModuleDir[len("servers/"):])
		if err != nil || got != nil {
			t.Fatalf("%s: ModuleBuildTags(%q) = %v, %v, want nil", n, gb.ModuleDir, got, err)
		}
	}
	reg := func(name, dir string, tags ...string) {
		Registry[name] = Adapter{Name: name, Bin: GoBinary{ModuleDir: "servers/" + dir, BuildTags: tags}}
		t.Cleanup(func() { delete(Registry, name) })
	}
	reg("zz-bt-a", "zz_bt_mod", "yieldnop")
	reg("zz-bt-b", "zz_bt_mod", "yieldnop")
	reg("zz-bt-c", "zz_bt_other", "yieldoff", "extra")
	if got, err := ModuleBuildTags("zz_bt_mod"); err != nil || !slices.Equal(got, []string{"yieldnop"}) {
		t.Errorf("zz_bt_mod: %v, %v", got, err)
	}
	if got, err := ModuleBuildTags("zz_bt_other"); err != nil || !slices.Equal(got, []string{"yieldoff", "extra"}) {
		t.Errorf("zz_bt_other: %v, %v", got, err)
	}
	if got, err := ModuleBuildTags("zz_bt_missing"); err != nil || got != nil {
		t.Errorf("zz_bt_missing: %v, %v", got, err)
	}
	reg("zz-bt-d", "zz_bt_mod", "yieldoff")
	if _, err := ModuleBuildTags("zz_bt_mod"); err == nil {
		t.Errorf("two columns of one module with different tags must be an error")
	}
	reg("zz-bt-e", "zz_bt_bad", "a,b")
	if _, err := ModuleBuildTags("zz_bt_bad"); err == nil {
		t.Errorf("a tag with a comma must be an error")
	}
}
