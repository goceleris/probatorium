package servers

import "testing"

func TestLoopArms(t *testing.T) {
	n := 0
	for name, s := range Registry {
		if len(name) > 8 && (name[len(name)-1] >= 'a' && name[len(name)-1] <= 'd') && name[len(name)-3] == 'r' {
			n++
			if name[len(name)-1] == 'c' && s.Engine[len(s.Engine)-4:] != "-w12" {
				t.Errorf("%s: engine %q, want the -w12 spec", name, s.Engine)
			}
		}
	}
	if n != 3*3*3*4 {
		t.Errorf("%d loop-count columns, want %d", n, 3*3*3*4)
	}
}
