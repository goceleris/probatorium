//go:build !frozenk

package hmx

// With the amended k_test.go: the next-call check reads the key through peek.
const e2eFrozen = false

func e2eSetPeek(kc *kcase, f func(g, it int) string) { kc.peek = f }
