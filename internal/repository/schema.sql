CREATE TABLE IF NOT EXISTS shipments (
  id           BIGSERIAL PRIMARY KEY,
  vendor_code  TEXT NOT NULL,
  shipment_id  TEXT NOT NULL UNIQUE,
  delivered_at DATE NOT NULL,
  weight_kg    NUMERIC NOT NULL CHECK (weight_kg > 0)
);
CREATE INDEX IF NOT EXISTS idx_shipments_delivered ON shipments (delivered_at, vendor_code);

CREATE TABLE IF NOT EXISTS payouts (
  id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  vendor_code    TEXT NOT NULL,
  week           TEXT NOT NULL,
  shipment_count INT NOT NULL,
  gross          BIGINT NOT NULL,
  tds            BIGINT NOT NULL,
  net            BIGINT NOT NULL,
  status         TEXT NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT','APPROVED','SENT')),
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (vendor_code, week)
);


CREATE TABLE IF NOT EXISTS payout_slabs (
  id           BIGSERIAL PRIMARY KEY,
  min_shipments INTEGER  NOT NULL,
  max_shipments  INTEGER  ,
  rate_paise BIGINT NOT NULL ,
  heavy_weight_kg       NUMERIC      NOT NULL DEFAULT 5,
  heavy_surcharge_paise BIGINT NOT NULL,
  tds_rate NUMERIC(5,2) NOT NULL,
  active BOOLEAN NOT NULL DEFAULT TRUE,

  CHECK(min_shipments >= 1),
  CHECK(max_shipments IS NULL OR max_shipments >=min_shipments),
  CHECK (rate_paise >= 0),
  CHECK(heavy_surcharge_paise >= 0),
  CHECK(tds_rate >= 0 AND tds_rate <= 100)
);


-- Seed the default rate card ONLY when the table is empty, so edits are never overwritten.
INSERT INTO payout_slabs (min_shipments, max_shipments, rate_paise, heavy_surcharge_paise, tds_rate)
SELECT v.min_shipments, v.max_shipments, v.rate_paise, v.heavy_surcharge_paise, v.tds_rate
FROM (VALUES
        (1,   500,               1200, 200, 2.00),
        (501, NULL::INTEGER,     1000, 200, 2.00)
     ) AS v(min_shipments, max_shipments, rate_paise, heavy_surcharge_paise, tds_rate)
WHERE NOT EXISTS (SELECT 1 FROM payout_slabs);
