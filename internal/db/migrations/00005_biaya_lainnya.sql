-- +goose Up
-- POS Mekar: biaya lainnya di nota barang datang (ongkir, biaya tak terduga).
-- kebutuhan-bisnis.md 11b, 5 Des 2026. Rancangan System Analyst v1.6. Di atas 00001-00004.

CREATE TABLE receipt_costs (
    id          INTEGER PRIMARY KEY,
    receipt_id  INTEGER NOT NULL REFERENCES receipts(id),
    line_no     INTEGER NOT NULL,
    description TEXT NOT NULL,                          -- mis. "Ongkos kirim", "Biaya bongkar"
    amount      INTEGER NOT NULL CHECK (amount > 0),    -- rupiah, tanpa PPN
    billed_to   TEXT NOT NULL CHECK (billed_to IN ('supplier','other')),
                                                        -- supplier: masuk tagihan/utang supplier
                                                        -- other   : dibayar ke pihak lain, di luar utang supplier
    payee       TEXT,                                   -- opsional untuk 'other', mis. "Ekspedisi JNT"
    UNIQUE (receipt_id, line_no)
);
CREATE INDEX idx_receipt_costs_receipt ON receipt_costs(receipt_id);

-- Bagian biaya lainnya per baris barang (masuk harga beli / HPP).
ALTER TABLE receipt_items ADD COLUMN cost_alloc INTEGER NOT NULL DEFAULT 0;

-- Ringkasan di header nota.
-- receipts.total TETAP = jumlah yang ditagih supplier (dasar utang & pembayaran supplier)
--   = subtotal - discount_amount + vat_amount + other_cost_supplier
ALTER TABLE receipts ADD COLUMN other_cost_supplier INTEGER NOT NULL DEFAULT 0;
ALTER TABLE receipts ADD COLUMN other_cost_other INTEGER NOT NULL DEFAULT 0;
-- Nilai barang masuk stok = Σ receipt_items.net_total = total + other_cost_other
ALTER TABLE receipts ADD COLUMN inventory_total INTEGER NOT NULL DEFAULT 0;
UPDATE receipts SET inventory_total = total;

-- +goose Down
ALTER TABLE receipts DROP COLUMN inventory_total;
ALTER TABLE receipts DROP COLUMN other_cost_other;
ALTER TABLE receipts DROP COLUMN other_cost_supplier;
ALTER TABLE receipt_items DROP COLUMN cost_alloc;
DROP TABLE receipt_costs;
