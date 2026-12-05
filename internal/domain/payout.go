package domain

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"
)

var (
	ErrBadInput          = errors.New("bad input")
	ErrNotFound          = errors.New("not found")
	ErrInvalidTransition = errors.New("invalid status transition")
)

type Status string

const (
	Draft    Status = "DRAFT"
	Approved Status = "APPROVED"
	Sent     Status = "SENT"
)

// Money is stored in paise (1 rupee = 100 paise) and printed as 6220.00
type Money int64

func (m Money) MarshalJSON() ([]byte, error) {
	return []byte(fmt.Sprintf("%d.%02d", m/100, m%100)), nil
}

type PayoutSlab struct {
	MinShipment    int
	MaxShipment    *int
	Rate           Money
	HeavyStructure Money
	TDSPoints      int
}

type Payout struct {
	ID            string `json:"id"`
	VendorCode    string `json:"vendor_code"`
	Week          string `json:"week"`
	ShipmentCount int    `json:"shipment_count"`
	Gross         Money  `json:"gross"`
	TDS           Money  `json:"tds"`
	Net           Money  `json:"net"`
	Status        Status `json:"status"`
}

// Calculate: first 500 shipments Rs12, the rest Rs10, +Rs2 per shipment over 5kg.
// TDS = 2% of gross, rounded half-up (integer math: (gross*2 + 50) / 100).
func Calculate(count, heavy int) (gross, tds, net Money) {
	base := min(count, 500)
	extra := max(count-500, 0)
	gross = Money(base*1200 + extra*1000 + heavy*200)
	tds = (gross*2 + 50) / 100
	net = gross - tds
	return
}

// CalculateDy is the dynamic version of Calculate: the slabs come from the database.
func CalculateDy(count, heavy int, slabs []PayoutSlab) (gross, tds, net Money, err error) {

	if count < 0 || heavy < 0 || heavy > count {
		return 0, 0, 0, fmt.Errorf("invalid shipment counts")
	}
	if len(slabs) == 0 {
		return 0, 0, 0, fmt.Errorf("no active slabs")
	}

	expMin := 1
	surcharge := slabs[0].HeavyStructure
	tdsRate := slabs[0].TDSPoints

	if surcharge < 0 || tdsRate < 0 || tdsRate > 10000 {
		return 0, 0, 0, fmt.Errorf("invalid payout")
	}

	for _, slab := range slabs {
		if slab.MinShipment != expMin {
			return 0, 0, 0, fmt.Errorf("gap in slab")
		}
		// surcharge and TDS apply to the whole payout, so every row must agree
		if slab.HeavyStructure != surcharge || slab.TDSPoints != tdsRate {
			return 0, 0, 0, fmt.Errorf("slabs have different surcharge or tds")
		}

		upper := count

		if slab.MaxShipment != nil {
			if *slab.MaxShipment < slab.MinShipment {
				return 0, 0, 0, fmt.Errorf("range issue")
			}
			upper = *slab.MaxShipment
		}

		if count >= slab.MinShipment {
			applicable := min(count, upper) - slab.MinShipment + 1
			if applicable > 0 {
				gross += Money(applicable) * slab.Rate
			}
		}

		if slab.MaxShipment == nil {
			expMin = -1
			break
		}
		expMin = *slab.MaxShipment + 1
	}

	// the loop only ends with expMin == -1 if it met the open-ended last slab
	if expMin != -1 {
		return 0, 0, 0, fmt.Errorf("last slab must have no upper limit")
	}

	gross += Money(heavy) * surcharge
	tds = (gross*Money(tdsRate) + 5000) / 10000
	net = gross - tds

	return gross, tds, net, nil
}

// CanTransition allows only DRAFT -> APPROVED -> SENT.
func CanTransition(from, to Status) bool {
	return (from == Draft && to == Approved) || (from == Approved && to == Sent)
}

var weekRe = regexp.MustCompile(`^(\d{4})-W(\d{2})$`)

// ParseISOWeek returns Monday (inclusive) and next Monday (exclusive).
func ParseISOWeek(s string) (time.Time, time.Time, error) {
	m := weekRe.FindStringSubmatch(s)
	if m == nil {
		return time.Time{}, time.Time{}, fmt.Errorf("week must look like 2026-W47")
	}
	y, _ := strconv.Atoi(m[1])
	w, _ := strconv.Atoi(m[2])
	jan4 := time.Date(y, 1, 4, 0, 0, 0, 0, time.UTC) // Jan 4 is always in ISO week 1
	offset := (int(jan4.Weekday()) + 6) % 7          // days since Monday
	mon := jan4.AddDate(0, 0, -offset+(w-1)*7)
	if yy, ww := mon.ISOWeek(); yy != y || ww != w {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid ISO week %s", s)
	}
	return mon, mon.AddDate(0, 0, 7), nil
}
