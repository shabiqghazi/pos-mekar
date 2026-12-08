-- +goose Up
-- POS Mekar: pembulatan pembayaran tunai ke atas ke ratusan terdekat
-- (keputusan pemilik 6 Des 2026). Rancangan System Analyst v1.11. Di atas 00001-00006.

-- Selisih pembulatan (rupiah, bisa + atau -) yang ikut dibayar/dikembalikan tunai.
-- Nilai barang & PPN TIDAK berubah; yang diterima tunai = total + cash_rounding.
ALTER TABLE sales ADD COLUMN cash_rounding INTEGER NOT NULL DEFAULT 0;            -- penjualan tunai / selisih tukar barang dibayar tunai
ALTER TABLE debt_payments ADD COLUMN cash_rounding INTEGER NOT NULL DEFAULT 0;    -- pelunasan utang tunai
ALTER TABLE customer_returns ADD COLUMN cash_rounding INTEGER NOT NULL DEFAULT 0; -- uang kembali retur / selisih tukar dikembalikan tunai

INSERT INTO settings (key, value) VALUES
    ('cash_rounding_unit', '100'),  -- 0 = tanpa pembulatan
    ('cash_rounding_mode', 'up');   -- penerimaan tunai: ke atas

-- +goose Down
DELETE FROM settings WHERE key IN ('cash_rounding_unit', 'cash_rounding_mode');
ALTER TABLE customer_returns DROP COLUMN cash_rounding;
ALTER TABLE debt_payments DROP COLUMN cash_rounding;
ALTER TABLE sales DROP COLUMN cash_rounding;
