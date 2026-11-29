package domain

import "testing"

func TestCalculate(t *testing.T) {
	cases := []struct {
		name                  string
		count, heavy          int
		gross, tds, net       Money
	}{
		{"zero", 0, 0, 0, 0, 0},
		{"one light", 1, 0, 1200, 24, 1176},
		{"one heavy", 1, 1, 1400, 28, 1372},
		{"exactly 500", 500, 0, 600000, 12000, 588000},
		{"501 crosses slab", 501, 0, 601000, 12020, 588980},
		{"worked example", 520, 10, 622000, 12440, 609560},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g, tds, n := Calculate(c.count, c.heavy)
			if g != c.gross || tds != c.tds || n != c.net {
				t.Fatalf("got %d/%d/%d want %d/%d/%d", g, tds, n, c.gross, c.tds, c.net)
			}
		})
	}
}

func TestTransitions(t *testing.T) {
	cases := []struct {
		from, to Status
		ok       bool
	}{
		{Draft, Approved, true},
		{Approved, Sent, true},
		{Draft, Sent, false},
		{Sent, Sent, false},
		{Approved, Approved, false},
		{Approved, Draft, false},
		{Sent, Approved, false},
	}
	for _, c := range cases {
		if got := CanTransition(c.from, c.to); got != c.ok {
			t.Errorf("%s -> %s: got %v want %v", c.from, c.to, got, c.ok)
		}
	}
}

func TestParseISOWeek(t *testing.T) {
	from, to, err := ParseISOWeek("2026-W47")
	if err != nil || from.Format("2006-01-02") != "2026-11-16" || to.Format("2006-01-02") != "2026-11-23" {
		t.Fatalf("got %v %v %v", from, to, err)
	}
	for _, bad := range []string{"2026-47", "2026-W00", "2026-W54", "abc"} {
		if _, _, err := ParseISOWeek(bad); err == nil {
			t.Errorf("%q should be invalid", bad)
		}
	}
}
