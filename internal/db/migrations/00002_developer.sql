-- +goose Up
-- Tambahan Developer di atas skema SA.

-- Jumlah dari konsumsi batch yang sudah dikembalikan (pembatalan / retur pembeli),
-- agar retur bertahap tidak membalik batch yang sama dua kali.
ALTER TABLE stock_consumptions ADD COLUMN reversed_qty INTEGER NOT NULL DEFAULT 0;

-- Pembatalan nota barang datang (salah input, 05 §10).
ALTER TABLE receipts ADD COLUMN status TEXT NOT NULL DEFAULT 'posted';
ALTER TABLE receipts ADD COLUMN cancel_reason TEXT;

INSERT INTO settings (key, value) VALUES
    ('paper_mm_default', '58'),
    ('kasir_sound', '1');

-- +goose Down
DELETE FROM settings WHERE key IN ('paper_mm_default', 'kasir_sound');
ALTER TABLE stock_consumptions DROP COLUMN reversed_qty;
ALTER TABLE receipts DROP COLUMN status;
ALTER TABLE receipts DROP COLUMN cancel_reason;
