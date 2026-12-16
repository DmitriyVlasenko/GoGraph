package version

import "testing"

func TestResolve(t *testing.T) {
	for _, c := range []struct{ name, linked, module, want string }{
		{"release build", "v0.1.0", "v0.1.0+dirty", "v0.1.0"},
		{"go install", "dev", "v0.1.0", "v0.1.0"},
		{"untagged commit", "dev", "v0.1.1-0.20261216120000-abcdefabcdef", "v0.1.1-0.20261216120000-abcdefabcdef"},
		{"go run or test binary", "dev", "(devel)", "dev"},
		{"no module version", "dev", "", "dev"},
	} {
		if got := resolve(c.linked, c.module); got != c.want {
			t.Errorf("%s: resolve(%q, %q) = %q, want %q", c.name, c.linked, c.module, got, c.want)
		}
	}
}
