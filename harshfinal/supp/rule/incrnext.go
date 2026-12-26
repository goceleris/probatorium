package hmx

// The amended rule for the NEXT call of the incr kind (the supplementary run, harshfinal/supp/README section in harshfinal/README.md).
//
// This file is the one source of the rule. It imports only the standard library, so that `go test ./supp/rule/` (the repository's checks) compiles
// the same bytes that harshfinal/supp/assemble.sh copies, unchanged, into the test binary as k_incrnext_test.go.
//
// The setting: the key holds 100, the first INCR returned 101 and left 101, then the connection was closed after the complete reply. The next call
// is a second INCR. A second INCR that is executed returns 102 and leaves 102. The frozen k_test.go applies the verify of the FIRST call (101 and 101)
// to the next call too, which fails every correct success and would pass a stale reply (101 handed to the second call).

import "fmt"

// incrNextWant is what a second INCR on the key must return, and what the key must hold afterwards.
const incrNextWant = "102"

type incrNextKind int

const (
	// incrNextNoVerdict: the call returned an error. As in the frozen block, an error is not judged by this rule (a hang, a panic and a wrong
	// error kind are judged by the other checks of the block, which are unchanged).
	incrNextNoVerdict incrNextKind = iota
	// incrNextPass: the call succeeded, the server executed it on a connection other than the one that was closed, it returned 102 and the key holds 102.
	incrNextPass
	// incrNextFail: the call succeeded and any of the three is not true (the stale reply, or a success the server never saw).
	incrNextFail
)

// incrNextVerdict judges one next call of the incr kind. err is the error the call returned; returned is the value it returned (printed with
// fmt.Sprint); key is the value the key holds when read through the control client straight from the server; seenOnSecondConn says whether the
// proxy saw the request on a connection that had not carried it before the next call. It is a pure function: no network, no clock.
func incrNextVerdict(err error, returned, key string, seenOnSecondConn bool) (incrNextKind, string) {
	if err != nil {
		return incrNextNoVerdict, ""
	}
	if returned == incrNextWant && key == incrNextWant && seenOnSecondConn {
		return incrNextPass, ""
	}
	why := fmt.Sprintf("amended rule: want %s / key %s / seen on a second connection (got %s / %q / %v)", incrNextWant, incrNextWant, returned, key, seenOnSecondConn)
	if returned == "101" {
		why = "STALE REPLY, " + why
	} else if !seenOnSecondConn {
		why = "NEVER EXECUTED, " + why
	}
	return incrNextFail, why
}
