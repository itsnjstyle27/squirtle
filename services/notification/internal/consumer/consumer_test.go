package consumer

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/twmb/franz-go/pkg/kgo"
)

func TestDeadLettersAreAlwaysStorable(t *testing.T) {
	storable := func(what, s string) {
		if !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
			t.Errorf("%s: Postgres would refuse %.40q", what, s)
		}
	}
	storable("binary body", printable([]byte{0xff, 0x00, 0x01}))
	storable("NUL in the body", printable([]byte("a\x00b")))
	h := headers(&kgo.Record{Headers: []kgo.RecordHeader{{Key: "dlq.error", Value: []byte("a\x00\xffb")}}})
	storable("header", h["dlq.error"])

	long := `{"note":"` + strings.Repeat("घ", 2000) + `"}`
	if got := printable([]byte(long)); !strings.HasPrefix(long, got) || len(got) < 4000 {
		t.Errorf("a long text body must be cut, not escaped: %.40q", got)
	}
}
