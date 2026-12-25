package postgres

import (
	"strings"
	"testing"
)

func TestText(t *testing.T) {
	for _, c := range []struct {
		name, in string
		max      int
		want     string
	}{
		{"short text is unchanged", "timeout", 20, "timeout"},
		{"cut to the limit", strings.Repeat("a", 30), 20, strings.Repeat("a", 20)},
		{"never cut inside a character", "aघघ", 5, "aघ"},
		{"NUL bytes dropped", "a\x00b", 20, "ab"},
		{"invalid UTF-8 replaced", "a\xffb", 20, "a\uFFFDb"},
	} {
		if got := Text(c.in, c.max); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
