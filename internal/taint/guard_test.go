/*
 * @file guard_test.go
 * @brief Tests for the syntactic check that decides whether a regular expression lets through only harmless text.
 * @author Santiago Caicedo
 */

package taint

import "testing"

func TestHarmlessPattern(t *testing.T) {
	yes := []string{
		`/^\d+$/`, `/^[0-9]+$/`, `/^[a-zA-Z0-9_]+$/`, `/^\w{1,32}$/`, `/^[a-z0-9_-]+$/i`, `#^[a-f0-9]{32}$#`,
		`/^\d+\.\d+\.\d+\.\d+$/`, `/\A[a-z]+\z/`, `/^v(\d+)-(\d+)$/`, `~^[\w.-]+$~D`, `/^[a-z]+\d*$/u`, `{^\d+$}`,
	}
	no := []string{
		``, `/`, `/^$`, `/\d+/`, `/^\d+/`, `/\d+$/`, `/^.*$/`, `/^.+$/s`, `/^[^<>]+$/`, `/^\d+$/m`, `/^\d+$/x`,
		`/^a|b$/`, `/^(a|b)$/`, `/^[a-z ]+$/`, `/^[a-z\/]+$/`, `/^\S+$/`, `/^[a-z'"]+$/`, `/^(?:a)$/`, `/^\d{1,$/`,
		`/^[a-z$/`, `/^[.-z]+$/`, `/^[A-z]+$/`, `/^[0-z]+$/`, `/^[\w-z]+$/`, `/^[a-Z]+$/`, `/^[9-0]+$/`, `/^\d+\$/`, `/^a b$/`, `/^\d+\\`, `a^\d+$a`, `/^[\s\d]+$/`, `/^<b>$/`,
	}
	for _, p := range yes {
		if !harmlessPattern(p) {
			t.Errorf("harmlessPattern(%q) = false, want true", p)
		}
	}
	for _, p := range no {
		if harmlessPattern(p) {
			t.Errorf("harmlessPattern(%q) = true, want false", p)
		}
	}
}

func FuzzHarmlessPattern(f *testing.F) {
	for _, seed := range []string{`/^\d+$/`, `/^[a-z`, `{^\w{1,}$}i`, `/^\`, `#^[\`} {
		f.Add(seed)
	}
	f.Fuzz(func(_ *testing.T, pattern string) {
		harmlessPattern(pattern) // must not panic or hang
	})
}
