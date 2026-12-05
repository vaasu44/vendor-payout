package service

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"vendorpayout/internal/domain"
	"vendorpayout/internal/repository"
)

type Service struct{ repo *repository.Repo }

func New(r *repository.Repo) *Service { return &Service{repo: r} }

type RowError struct {
	Row    int    `json:"row"`
	Reason string `json:"reason"`
}
type UploadResult struct {
	TotalRows  int        `json:"total_rows"`
	Inserted   int        `json:"inserted"`
	Duplicates int        `json:"duplicates"`
	Errors     []RowError `json:"errors"`
}

var decimalRe = regexp.MustCompile(`^\d+(\.\d+)?$`)
var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func (s *Service) Upload(ctx context.Context, in io.Reader) (*UploadResult, error) {
	r := csv.NewReader(in)
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true

	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("%w: cannot read CSV header", domain.ErrBadInput)
	}
	idx := map[string]int{}
	for i, h := range header {
		idx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	for _, c := range []string{"vendor_code", "shipment_id", "delivered_at", "weight_kg"} {
		if _, ok := idx[c]; !ok {
			return nil, fmt.Errorf("%w: missing column %s", domain.ErrBadInput, c)
		}
	}

	res := &UploadResult{Errors: []RowError{}}
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			line := 0
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				line = pe.Line
			}
			res.TotalRows++
			res.Errors = append(res.Errors, RowError{line, "malformed row"})
			continue
		}
		line, _ := r.FieldPos(0) // real file line number (header = row 1)
		res.TotalRows++

		sh, reason := parseRow(rec, idx)
		if reason != "" {
			res.Errors = append(res.Errors, RowError{line, reason})
			continue
		}
		inserted, err := s.repo.InsertShipment(ctx, sh)
		if err != nil {
			return nil, err
		}
		if inserted {
			res.Inserted++
		} else {
			res.Duplicates++
		}
	}
	return res, nil
}

func parseRow(rec []string, idx map[string]int) (repository.Shipment, string) {
	get := func(name string) string {
		if i := idx[name]; i < len(rec) {
			return strings.TrimSpace(rec[i])
		}
		return ""
	}
	var sh repository.Shipment
	if sh.VendorCode = get("vendor_code"); sh.VendorCode == "" {
		return sh, "vendor_code is required"
	}
	if sh.ShipmentID = get("shipment_id"); sh.ShipmentID == "" {
		return sh, "shipment_id is required"
	}
	d, err := time.Parse("2006-01-02", get("delivered_at"))
	if err != nil {
		return sh, "invalid delivered_at"
	}
	sh.DeliveredAt = d
	w := get("weight_kg")
	if f, err := strconv.ParseFloat(w, 64); !decimalRe.MatchString(w) || err != nil || f <= 0 {
		return sh, "invalid weight_kg"
	}
	sh.WeightKg = w
	return sh, ""
}

// func (s *Service) Calculate(ctx context.Context, week string) ([]domain.Payout, error) {
// 	from, to, err := domain.ParseISOWeek(week)
// 	if err != nil {
// 		return nil, fmt.Errorf("%w: %v", domain.ErrBadInput, err)
// 	}
// 	return s.repo.CalculateWeek(ctx, week, from, to, domain.Calculate)
// }

func (s *Service) Calculate(ctx context.Context, week string) ([]domain.Payout, error) {
	from, to, err := domain.ParseISOWeek(week)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", domain.ErrBadInput, err)
	}

	slabs, err := s.repo.GetSlabs(ctx)
	if err != nil {
		return nil, err
	}

	calc := func(count, heavy int) (domain.Money, domain.Money, domain.Money, error) {
		return domain.CalculateDy(count, heavy, slabs)
	}
	return s.repo.CalculateWeek(ctx, week, from, to, calc)
}

func (s *Service) List(ctx context.Context, week string, limit, offset int) ([]domain.Payout, error) {
	if week != "" {
		if _, _, err := domain.ParseISOWeek(week); err != nil {
			return nil, fmt.Errorf("%w: %v", domain.ErrBadInput, err)
		}
	}
	return s.repo.List(ctx, week, limit, offset)
}

func (s *Service) Approve(ctx context.Context, id string) (*domain.Payout, error) {
	return s.move(ctx, id, domain.Approved)
}
func (s *Service) Send(ctx context.Context, id string) (*domain.Payout, error) {
	return s.move(ctx, id, domain.Sent)
}
func (s *Service) move(ctx context.Context, id string, to domain.Status) (*domain.Payout, error) {
	if !uuidRe.MatchString(id) {
		return nil, fmt.Errorf("%w: id must be a UUID", domain.ErrBadInput)
	}
	return s.repo.Transition(ctx, id, to)
}
