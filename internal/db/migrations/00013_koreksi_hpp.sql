-- +goose Up
-- POS Mekar v1.3.2: koreksi harga beli stok minus dicatat di laporan keuangan pada saat koreksinya
-- (stock_consumptions.corrected_at), bukan di tanggal penjualan lama. Rancangan: docs/02-system/18 §4a.
CREATE INDEX idx_consumptions_corrected ON stock_consumptions(corrected_at) WHERE corrected_at IS NOT NULL;

-- +goose Down
DROP INDEX idx_consumptions_corrected;
