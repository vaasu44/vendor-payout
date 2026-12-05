package repository

import (
	"context"
	_ "embed"
	"errors"
	"time"

	"vendorpayout/internal/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schema string

type Repo struct{ db *pgxpool.Pool }

func New(db *pgxpool.Pool) *Repo { return &Repo{db: db} }

func (r *Repo) Migrate(ctx context.Context) error {
	_, err := r.db.Exec(ctx, schema)
	return err
}

type Shipment struct {
	VendorCode  string
	ShipmentID  string
	DeliveredAt time.Time
	WeightKg    string // kept as text so decimals stay exact
}

// InsertShipment returns false if shipment_id already existed (duplicate).
func (r *Repo) InsertShipment(ctx context.Context, s Shipment) (bool, error) {
	tag, err := r.db.Exec(ctx,
		`INSERT INTO shipments (vendor_code, shipment_id, delivered_at, weight_kg)
		 VALUES ($1, $2, $3, $4::text::numeric)
		 ON CONFLICT (shipment_id) DO NOTHING`,
		s.VendorCode, s.ShipmentID, s.DeliveredAt, s.WeightKg)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

const cols = `id::text, vendor_code, week, shipment_count, gross, tds, net, status`

func scan(row pgx.Row, p *domain.Payout) error {
	return row.Scan(&p.ID, &p.VendorCode, &p.Week, &p.ShipmentCount, &p.Gross, &p.TDS, &p.Net, &p.Status)
}

// CalculateWeek: aggregate + upsert in ONE transaction (atomic).
// Only DRAFT payouts are recalculated; APPROVED/SENT are never touched.
func (r *Repo) CalculateWeek(ctx context.Context, week string, from, to time.Time,
	calc func(count, heavy int) (domain.Money, domain.Money, domain.Money, error)) ([]domain.Payout, error) {

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	rows, err := tx.Query(ctx,
		`SELECT vendor_code, COUNT(*), COUNT(*) FILTER (WHERE weight_kg > 5)
		 FROM shipments WHERE delivered_at >= $1 AND delivered_at < $2
		 GROUP BY vendor_code ORDER BY vendor_code`, from, to)
	if err != nil {
		return nil, err
	}
	type agg struct {
		vendor       string
		count, heavy int
	}
	var aggs []agg
	for rows.Next() {
		var a agg
		if err := rows.Scan(&a.vendor, &a.count, &a.heavy); err != nil {
			return nil, err
		}
		aggs = append(aggs, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for _, a := range aggs {
		// g, t, n := calc(a.count, a.heavy)
		g, t, n, err := calc(a.count, a.heavy)
		if err != nil {
			return nil, err
		}
		_, err = tx.Exec(ctx,
			`INSERT INTO payouts (vendor_code, week, shipment_count, gross, tds, net)
			 VALUES ($1,$2,$3,$4,$5,$6)
			 ON CONFLICT (vendor_code, week) DO UPDATE
			   SET shipment_count=EXCLUDED.shipment_count, gross=EXCLUDED.gross,
			       tds=EXCLUDED.tds, net=EXCLUDED.net, updated_at=now()
			   WHERE payouts.status = 'DRAFT'`,
			a.vendor, week, a.count, int64(g), int64(t), int64(n))
		if err != nil {
			return nil, err
		}
	}

	out, err := list(ctx, tx, week, 1000000, 0)
	if err != nil {
		return nil, err
	}
	return out, tx.Commit(ctx)
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func list(ctx context.Context, q querier, week string, limit, offset int) ([]domain.Payout, error) {
	rows, err := q.Query(ctx,
		`SELECT `+cols+` FROM payouts WHERE ($1 = '' OR week = $1)
		 ORDER BY week, vendor_code LIMIT $2 OFFSET $3`, week, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.Payout{}
	for rows.Next() {
		var p domain.Payout
		if err := scan(rows, &p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *Repo) List(ctx context.Context, week string, limit, offset int) ([]domain.Payout, error) {
	return list(ctx, r.db, week, limit, offset)
}

// GetSlabs reads the active rate card (slabs) from the payout_slabs table.
func (r *Repo) GetSlabs(ctx context.Context) ([]domain.PayoutSlab, error) {
	rows, err := r.db.Query(ctx, `
        SELECT
            min_shipments,
            max_shipments,
            rate_paise,
            heavy_surcharge_paise,
            (tds_rate * 100)::INTEGER
        FROM payout_slabs
        WHERE active = TRUE
        ORDER BY min_shipments
    `)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var slabs []domain.PayoutSlab

	for rows.Next() {
		var slab domain.PayoutSlab
		var maxShipment *int

		err := rows.Scan(
			&slab.MinShipment,
			&maxShipment,
			&slab.Rate,
			&slab.HeavyStructure,
			&slab.TDSPoints,
		)
		if err != nil {
			return nil, err
		}

		slab.MaxShipment = maxShipment
		slabs = append(slabs, slab)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return slabs, nil
}

// Transition locks the row, checks the rule, updates. Two concurrent
// "send" calls can't both succeed because the second waits, then sees SENT.
func (r *Repo) Transition(ctx context.Context, id string, to domain.Status) (*domain.Payout, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var cur domain.Status
	err = tx.QueryRow(ctx, `SELECT status FROM payouts WHERE id = $1::uuid FOR UPDATE`, id).Scan(&cur)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if !domain.CanTransition(cur, to) {
		return nil, errors.Join(domain.ErrInvalidTransition,
			errors.New("cannot move from "+string(cur)+" to "+string(to)))
	}
	var p domain.Payout
	err = scan(tx.QueryRow(ctx,
		`UPDATE payouts SET status=$2, updated_at=now() WHERE id=$1::uuid RETURNING `+cols,
		id, string(to)), &p)
	if err != nil {
		return nil, err
	}
	return &p, tx.Commit(ctx)
}
