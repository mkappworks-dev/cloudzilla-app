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

func TestPEP440_Order(t *testing.T) {
	assertOrder(t, pep440Scheme, []string{
		"1.0.dev456",
		"1.0a1",
		"1.0a2.dev456",
		"1.0a12.dev456",
		"1.0a12",
		"1.0b1.dev456",
		"1.0b2",
		"1.0b2.post345.dev456",
		"1.0b2.post345",
		"1.0rc1.dev456",
		"1.0rc1",
		"1.0",
		"1.0.post456.dev34",
		"1.0.post456",
		"1.0.15",
		"1.1.dev1",
		"2.0",
		"1!0.1",
		"1!1.0",
	})
}

func TestPEP440_Normalisation(t *testing.T) {
	for _, pair := range [][2]string{
		{"1.0", "1.0.0"},
		{"1.0+ubuntu.1", "1.0"},
		{"1.0-alpha1", "1.0a1"},
		{"1.0.preview2", "1.0rc2"},
		{"1.0-1", "1.0.post1"},
		{"1.0.rev1", "1.0.post1"},
		{"v1.2", "1.2"},
		{"0!1.0", "1.0"},
		{"1.0C3", "1.0rc3"},
	} {
		assertEqualVersions(t, pep440Scheme, pair[0], pair[1])
	}
}

func TestPEP440_Unparseable(t *testing.T) {
	assertUnparseable(t, pep440Scheme, "", "abc", "1.0.x", "1.0.*", "1.0 beta", "==1.0", "1..0")
}

func TestGem_Order(t *testing.T) {
	assertOrder(t, gemScheme, []string{
		"0.9",
		"1.0.0.a",
		"1.0.0.b1",
		"1.0.0.pre",
		"1.0.0.rc1",
		"1.0.0",
		"1.0.1",
		"1.9",
		"1.10",
		"2.0.9",
		"2.0.9.1",
		"2.1.0.beta",
		"2.1.0",
	})
}

func TestGem_Equality(t *testing.T) {
	assertEqualVersions(t, gemScheme, "1.0", "1.0.0")
	assertEqualVersions(t, gemScheme, "1.0.0-rc1", "1.0.0.pre.rc1")
	assertEqualVersions(t, gemScheme, "1.0.0.rc1", "1.0.0rc1")
}

func TestGem_Unparseable(t *testing.T) {
	assertUnparseable(t, gemScheme, "", "a.b", "1..2", "1.0 beta", "~> 1.0", ".1")
}

func TestGemPlatformSuffix(t *testing.T) {
	for in, want := range map[string]string{
		"1.15.4-x86_64-linux": "1.15.4",
		"1.16.2-arm64-darwin": "1.16.2",
		"9.4.3.0-java":        "9.4.3.0",
		"1.13.10-x64-mingw32": "1.13.10",
		"1.0.0-rc1":           "1.0.0-rc1",
		"2.2.3":               "2.2.3",
	} {
		if got := stripGemPlatform(in); got != want {
			t.Errorf("stripGemPlatform(%q) = %q, want %q", in, got, want)
		}
	}
}
