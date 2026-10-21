package domain

import "testing"

func TestNormalize(t *testing.T) {
	q := Query{Search: "  MiLK  ", IDs: []string{"a", " a ", "", "b"}, Limit: 10_000}.Normalize()
	if q.Search != "milk" || q.Limit != DefaultLimit || len(q.IDs) != 2 {
		t.Fatalf("got %+v", q)
	}
}

func TestLikePatternEscapesWildcards(t *testing.T) {
	if got := LikePattern(`50%_off\`); got != `%50\%\_off\\%` {
		t.Fatalf("got %q", got)
	}
}
