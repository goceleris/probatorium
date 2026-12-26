package hmx

import (
	"errors"
	"strings"
	"testing"
)

// frozenIncrNext is the check the frozen k_test.go applies to the next call: the verify of the FIRST call of the kind (returned 101, key holds 101),
// with no look at the proxy. It is here only to show that the table below can fail it (TestTheTableFailsTheFrozenCondition).
func frozenIncrNext(err error, returned, key string, _ bool) (incrNextKind, string) {
	if err != nil {
		return incrNextNoVerdict, ""
	}
	if returned == "101" && key == "101" {
		return incrNextPass, ""
	}
	return incrNextFail, "frozen verify: want 101 / 101"
}

type incrNextCase struct {
	name     string
	err      error
	returned string
	key      string
	seen     bool
	want     incrNextKind
	mention  string // a part of the explanation, "" = none expected
}

func incrNextTable() []incrNextCase {
	connLost := errors.New("connection closed")
	return []incrNextCase{
		{"102 and 102, seen on a second connection: pass", nil, "102", "102", true, incrNextPass, ""},
		{"101 and 101, seen: the stale reply, FAIL", nil, "101", "101", true, incrNextFail, "STALE REPLY"},
		{"101 and 101, not seen: the stale reply, FAIL", nil, "101", "101", false, incrNextFail, "STALE REPLY"},
		{"returned 101, key 102: FAIL", nil, "101", "102", true, incrNextFail, "STALE REPLY"},
		{"returned 102, key 101: FAIL", nil, "102", "101", true, incrNextFail, ""},
		{"102 and 102 but the server never saw the request: FAIL", nil, "102", "102", false, incrNextFail, "NEVER EXECUTED"},
		{"returned 103, key 103: FAIL", nil, "103", "103", true, incrNextFail, ""},
		{"returned 102, key empty (control read failed): FAIL", nil, "102", "", true, incrNextFail, ""},
		{"nothing returned (nil value), key 102: FAIL", nil, "<nil>", "102", true, incrNextFail, ""},
		{"an error with the passing values: not a verdict", connLost, "102", "102", true, incrNextNoVerdict, ""},
		{"an error with the stale values: not a verdict", connLost, "101", "101", false, incrNextNoVerdict, ""},
		{"an error with nothing else: not a verdict", connLost, "", "", false, incrNextNoVerdict, ""},
	}
}

func TestIncrNextVerdict(t *testing.T) {
	for _, c := range incrNextTable() {
		t.Run(c.name, func(t *testing.T) {
			got, why := incrNextVerdict(c.err, c.returned, c.key, c.seen)
			if got != c.want {
				t.Fatalf("verdict %d, want %d (%s)", got, c.want, why)
			}
			if c.want == incrNextFail && why == "" {
				t.Error("a FAIL carries no explanation")
			}
			if c.want != incrNextFail && why != "" {
				t.Errorf("a non-FAIL carries an explanation: %s", why)
			}
			if c.mention != "" && !strings.Contains(why, c.mention) {
				t.Errorf("explanation %q lacks %q", why, c.mention)
			}
		})
	}
}

// The check must be able to fail: the same table, run against the frozen condition, disagrees on the cases that matter. The first disagreement is that the
// frozen condition fails every correct success (102 and 102); the second is that it passes the stale reply (101 and 101). If someone replaces
// incrNextVerdict with the frozen condition, TestIncrNextVerdict fails on these cases (three of the twelve).
func TestTheTableFailsTheFrozenCondition(t *testing.T) {
	var wrongly []string
	for _, c := range incrNextTable() {
		if got, _ := frozenIncrNext(c.err, c.returned, c.key, c.seen); got != c.want {
			wrongly = append(wrongly, c.name)
		}
	}
	has := func(prefix string) bool {
		for _, n := range wrongly {
			if strings.HasPrefix(n, prefix) {
				return true
			}
		}
		return false
	}
	if !has("102 and 102, seen on a second connection") {
		t.Error("the table does not fail the frozen condition on a correct success")
	}
	if !has("101 and 101, seen") {
		t.Error("the table does not fail the frozen condition on the stale reply")
	}
	if len(wrongly) < 3 {
		t.Errorf("the frozen condition disagrees with the table on only %d cases: %v", len(wrongly), wrongly)
	}
}

// Whatever the values, a nil error with anything but the exact amended outcome never passes, and an error is never a verdict.
func TestIncrNextVerdictExhaustive(t *testing.T) {
	vals := []string{"", "<nil>", "0", "100", "101", "102", "103", "-1", "1020", "102 "}
	for _, ret := range vals {
		for _, key := range vals {
			for _, seen := range []bool{false, true} {
				got, _ := incrNextVerdict(nil, ret, key, seen)
				want := incrNextFail
				if ret == "102" && key == "102" && seen {
					want = incrNextPass
				}
				if got != want {
					t.Errorf("returned %q key %q seen %v: verdict %d, want %d", ret, key, seen, got, want)
				}
				if e, _ := incrNextVerdict(errors.New("x"), ret, key, seen); e != incrNextNoVerdict {
					t.Errorf("an error with %q %q %v gave a verdict", ret, key, seen)
				}
			}
		}
	}
}
