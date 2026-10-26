package domain

import "testing"

func TestNormalize(t *testing.T) {
	q := Query{Search: "  MiLK  ", IDs: []string{"a", " a ", "", "b"}, Limit: 10_000, Sort: "bogus"}.Normalize()
	if q.Search != "milk" || q.Limit != DefaultLimit || len(q.IDs) != 2 || q.Sort != SortRelevance {
		t.Fatalf("got %+v", q)
	}
}

func TestLikePatternEscapesWildcards(t *testing.T) {
	if got := LikePattern(`50%_off\`); got != `%50\%\_off\\%` {
		t.Fatalf("got %q", got)
	}
}

func TestSectionsKeepDisplayOrder(t *testing.T) {
	got := Sections([]Category{
		{ID: "fv", Section: "Grocery"}, {ID: "sm", Section: "Snacks"}, {ID: "db", Section: "Grocery"},
	})
	if len(got) != 2 || got[0].Name != "Grocery" || len(got[0].CategoryIDs) != 2 || got[1].CategoryIDs[0] != "sm" {
		t.Fatalf("got %+v", got)
	}
}
