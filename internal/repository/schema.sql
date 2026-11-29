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
