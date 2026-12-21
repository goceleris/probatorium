package main

import (
	"fmt"
	"strings"
	"testing"
)

// ITM98VAL lane (21 Dec 2026; this branch only, never for the probatorium main branch): parseArms keeps parsing the space form exactly as before, also reads
// the comma form (and a mix), and refuses what it refused before.
func TestParseArmsSpaceCommaMixedAndMalformed(t *testing.T) {
	a, b, c := "A="+testSHA, "B="+branchSHA, "C="+testSHA
	parse := func(s string) ([]Arm, []string) {
		var errs []string
		arms := parseArms(s, func(f string, args ...any) { errs = append(errs, fmt.Sprintf(f, args...)) })
		return arms, errs
	}
	names := func(arms []Arm) string {
		var out []string
		for _, x := range arms {
			out = append(out, x.Name+"="+x.Ref)
		}
		return strings.Join(out, " ")
	}
	for _, tc := range []struct{ name, in, want string }{
		{"space form, two arms", a + " " + b, a + " " + b},
		{"space form, three arms, extra blanks", " " + a + "   " + b + "\t" + c + " ", a + " " + b + " " + c},
		{"comma form, two arms", a + "," + b, a + " " + b},
		{"comma form, three arms", a + "," + b + "," + c, a + " " + b + " " + c},
		{"mixed comma and space", a + "," + b + " " + c, a + " " + b + " " + c},
		{"comma then a blank", a + ", " + b, a + " " + b},
		{"an empty field between commas is ignored, as a double blank is", a + ",," + b, a + " " + b},
	} {
		arms, errs := parse(tc.in)
		if len(errs) != 0 || names(arms) != tc.want {
			t.Errorf("%s: %q gave arms %q errors %v, want %q", tc.name, tc.in, names(arms), errs, tc.want)
		}
		// the space form of the same arms parses to the same arms
		armsSp, errsSp := parse(tc.want)
		if len(errsSp) != 0 || names(armsSp) != names(arms) {
			t.Errorf("%s: the space form %q gave %q errors %v, differs from %q", tc.name, tc.want, names(armsSp), errsSp, names(arms))
		}
	}
	for _, tc := range []struct{ name, in, want string }{
		{"empty", "", "2 to 4 arms"},
		{"one arm", a, "2 to 4 arms"},
		{"one arm and a trailing comma", a + ",", "2 to 4 arms"},
		{"a leading comma and one arm", "," + a, "2 to 4 arms"},
		{"five arms", a + "," + b + "," + c + ",D=" + testSHA + ",E=" + testSHA, "2 to 4 arms"},
		{"an arm without a ref", a + ",B", "NAME=REF"},
		{"a name that starts with a lower case letter", a + ",b=" + branchSHA, "NAME=REF"},
		{"a name of nine characters", a + ",Abcdefghi=" + branchSHA, "NAME=REF"},
		{"the same name twice", a + "," + a, "named twice"},
		{"a pull ref", a + ",B=refs/pull/1/head", "pull"},
		{"a ref with two dots", a + ",B=x..y", "not a valid git ref name"},
		{"a ref that starts with a dash", a + ",B=-x", "celeris_ref arm B"},
	} {
		arms, errs := parse(tc.in)
		if len(errs) == 0 || !strings.Contains(strings.Join(errs, "\n"), tc.want) {
			t.Errorf("%s: %q gave arms %q errors %v, want a refusal containing %q", tc.name, tc.in, names(arms), errs, tc.want)
		}
		if strings.Contains(tc.in, " ") || !strings.Contains(tc.in, ",") {
			continue
		}
		// the same malformed input written with spaces is refused the same way
		_, errsSp := parse(strings.ReplaceAll(tc.in, ",", " "))
		if len(errsSp) == 0 {
			t.Errorf("%s: the space form of %q is accepted", tc.name, tc.in)
		}
	}
}
