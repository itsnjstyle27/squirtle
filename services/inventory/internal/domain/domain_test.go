package domain

import (
	"math"
	"testing"
)

var stores = []Store{
	{ID: "blr-indiranagar", Lat: 12.9719, Lng: 77.6412, RadiusM: 3000},
	{ID: "blr-koramangala", Lat: 12.9352, Lng: 77.6245, RadiusM: 3000},
	{ID: "blr-hsr", Lat: 12.9116, Lng: 77.6474, RadiusM: 3000},
	{ID: "blr-jayanagar", Lat: 12.9250, Lng: 77.5938, RadiusM: 3000},
}

func TestHaversine(t *testing.T) {
	// Indiranagar to Koramangala is about 4.5 km.
	d := HaversineM(12.9719, 77.6412, 12.9352, 77.6245)
	if math.Abs(d-4480) > 150 {
		t.Fatalf("distance = %.0f m", d)
	}
}

func TestNearest(t *testing.T) {
	cases := []struct {
		name     string
		lat, lng float64
		want     string
	}{
		{"next to Indiranagar store", 12.9784, 77.6408, "blr-indiranagar"},
		{"Koramangala 5th block", 12.9345, 77.6190, "blr-koramangala"},
		{"HSR sector 2", 12.9105, 77.6460, "blr-hsr"},
		{"Whitefield is out of range", 12.9698, 77.7500, ""},
		{"MG Road is just outside every radius", 12.9756, 77.6050, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Nearest(stores, tc.lat, tc.lng)
			if tc.want == "" {
				if got.Serviceable {
					t.Fatalf("expected not serviceable, got %s", got.Store.ID)
				}
				return
			}
			if !got.Serviceable || got.Store.ID != tc.want {
				t.Fatalf("got %+v, want %s", got, tc.want)
			}
			if got.ETAMinutes < 7 || got.ETAMinutes > 12 {
				t.Fatalf("eta %d out of range", got.ETAMinutes)
			}
		})
	}
}

func TestNormalizeLinesMergesAndSorts(t *testing.T) {
	got, err := NormalizeLines([]Line{{"b", 1}, {"a", 2}, {"b", 3}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != (Line{"a", 2}) || got[1] != (Line{"b", 4}) {
		t.Fatalf("got %+v", got)
	}
	for _, bad := range [][]Line{nil, {{"a", 0}}, {{"", 1}}, {{"a", 51}}} {
		if _, err := NormalizeLines(bad); err == nil {
			t.Errorf("%+v should be rejected", bad)
		}
	}
}
