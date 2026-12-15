package service

import "testing"

// assertOrder checks that every version sorts strictly before the next under scheme.
func assertOrder(t *testing.T, scheme versionScheme, ordered []string) {
	t.Helper()
	for i := 0; i+1 < len(ordered); i++ {
		a, okA := scheme.parse(ordered[i])
		b, okB := scheme.parse(ordered[i+1])
		if !okA || !okB {
			t.Fatalf("parse %q=%v %q=%v", ordered[i], okA, ordered[i+1], okB)
		}
		if c := a.compare(b); c >= 0 {
			t.Errorf("%q vs %q = %d, want < 0", ordered[i], ordered[i+1], c)
		}
		if c := b.compare(a); c <= 0 {
			t.Errorf("%q vs %q = %d, want > 0", ordered[i+1], ordered[i], c)
		}
	}
}

func assertEqualVersions(t *testing.T, scheme versionScheme, a, b string) {
	t.Helper()
	va, okA := scheme.parse(a)
	vb, okB := scheme.parse(b)
	if !okA || !okB || va.compare(vb) != 0 {
		t.Errorf("%q and %q should be equal (parsed %v %v)", a, b, okA, okB)
	}
}

func assertUnparseable(t *testing.T, scheme versionScheme, inputs ...string) {
	t.Helper()
	for _, in := range inputs {
		if _, ok := scheme.parse(in); ok {
			t.Errorf("%q should not parse", in)
		}
	}
}

func TestSemver_Order(t *testing.T) {
	assertOrder(t, semverScheme, []string{
		"0.0.0-20210101000000-abcdef123456",
		"0.9.0",
		"1.0.0-alpha",
		"1.0.0-alpha.1",
		"1.0.0-alpha.beta",
		"1.0.0-beta",
		"1.0.0-beta.2",
		"1.0.0-beta.11",
		"1.0.0-rc.1",
		"1.0.0",
		"1.0.1",
		"1.2.0",
		"1.10.0",
		"10.0.0",
	})
}

func TestSemver_GoPrefixAndBuildMetadata(t *testing.T) {
	assertEqualVersions(t, semverScheme, "v5.11.0", "5.11.0")
	assertEqualVersions(t, semverScheme, "v2.0.0+incompatible", "2.0.0")
	assertEqualVersions(t, semverScheme, "1.0.0+build.1", "1.0.0+build.2")
}

func TestSemver_Unparseable(t *testing.T) {
	assertUnparseable(t, semverScheme, "", "1", "1.2", "1.2.3.4", "^1.2.3", "latest", "1.2.x", "1.2.3-", "v", "1.2.3-a..b")
}
