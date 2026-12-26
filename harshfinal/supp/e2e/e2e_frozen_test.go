//go:build frozenk

package hmx

// With the FROZEN k_test.go (built with -tags frozenk): there is no peek, the next-call check is the frozen verify.
const e2eFrozen = true

func e2eSetPeek(_ *kcase, _ func(g, it int) string) {}
