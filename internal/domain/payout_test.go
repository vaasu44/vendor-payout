package domain

import "testing"

func TestCalculate(t *testing.T) {
	cases := []struct {
		name            string
		count, heavy    int
		gross, tds, net Money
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

// the same rate card as Calculate, but expressed as slabs (what the DB holds)
func defaultSlabs() []PayoutSlab {
	upTo := 500
	return []PayoutSlab{
		{MinShipment: 1, MaxShipment: &upTo, Rate: 1200, HeavyStructure: 200, TDSPoints: 200},
		{MinShipment: 501, MaxShipment: nil, Rate: 1000, HeavyStructure: 200, TDSPoints: 200},
	}
}

func TestCalculateDy(t *testing.T) {
	cases := []struct {
		name            string
		count, heavy    int
		gross, tds, net Money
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
			g, tds, n, err := CalculateDy(c.count, c.heavy, defaultSlabs())
			if err != nil {
				t.Fatal(err)
			}
			if g != c.gross || tds != c.tds || n != c.net {
				t.Fatalf("got %d/%d/%d want %d/%d/%d", g, tds, n, c.gross, c.tds, c.net)
			}
		})
	}
}

func TestCalculateDyCustomSlabs(t *testing.T) {
	first, second := 100, 300
	slabs := []PayoutSlab{
		{MinShipment: 1, MaxShipment: &first, Rate: 1500, HeavyStructure: 300, TDSPoints: 200},
		{MinShipment: 101, MaxShipment: &second, Rate: 1200, HeavyStructure: 300, TDSPoints: 200},
		{MinShipment: 301, MaxShipment: nil, Rate: 1000, HeavyStructure: 300, TDSPoints: 200},
	}
	cases := []struct {
		name            string
		count, heavy    int
		gross, tds, net Money
	}{
		{"top of first slab", 100, 0, 150000, 3000, 147000},
		{"first of second slab", 101, 0, 151200, 3024, 148176},
		{"into third slab", 350, 0, 440000, 8800, 431200},
		{"third slab with heavy", 350, 10, 443000, 8860, 434140},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g, tds, n, err := CalculateDy(c.count, c.heavy, slabs)
			if err != nil {
				t.Fatal(err)
			}
			if g != c.gross || tds != c.tds || n != c.net {
				t.Fatalf("got %d/%d/%d want %d/%d/%d", g, tds, n, c.gross, c.tds, c.net)
			}
		})
	}
}

func TestCalculateDyTDSRate(t *testing.T) {
	slabs := defaultSlabs()
	slabs[0].TDSPoints = 1000 // 10%
	slabs[1].TDSPoints = 1000
	g, tds, n, err := CalculateDy(500, 0, slabs)
	if err != nil || g != 600000 || tds != 60000 || n != 540000 {
		t.Fatalf("10%% TDS: got %d/%d/%d err=%v", g, tds, n, err)
	}
}

func TestCalculateDyInvalid(t *testing.T) {
	upTo := 500

	gap := defaultSlabs()
	gap[1].MinShipment = 600

	lastHasLimit := []PayoutSlab{
		{MinShipment: 1, MaxShipment: &upTo, Rate: 1200, HeavyStructure: 200, TDSPoints: 200},
	}

	mixedTDS := defaultSlabs()
	mixedTDS[1].TDSPoints = 500

	tdsTooHigh := defaultSlabs()
	tdsTooHigh[0].TDSPoints = 10001
	tdsTooHigh[1].TDSPoints = 10001

	cases := []struct {
		name  string
		slabs []PayoutSlab
	}{
		{"no slabs", nil},
		{"gap between slabs", gap},
		{"last slab has a limit", lastHasLimit},
		{"different tds per slab", mixedTDS},
		{"tds too high", tdsTooHigh},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, _, _, err := CalculateDy(10, 0, c.slabs); err == nil {
				t.Fatal("expected an error")
			}
		})
	}

	if _, _, _, err := CalculateDy(5, 6, defaultSlabs()); err == nil {
		t.Fatal("heavy > count should be an error")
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
