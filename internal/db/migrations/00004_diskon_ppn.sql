-- +goose Up
-- POS Mekar: diskon nota pembelian, PPN pembelian, PPN penjualan
-- (kebutuhan-bisnis.md 11b & 11c, 5 Des 2026). Rancangan System Analyst v1.5.
-- Dijalankan di atas 00001 + 00002 + 00003.

-- ---------- Pembelian (barang datang) ----------
-- receipts.total tetap = total akhir nota (dasar utang supplier) = subtotal - discount_amount + vat_amount.
ALTER TABLE receipts ADD COLUMN subtotal INTEGER NOT NULL DEFAULT 0;          -- Σ receipt_items.total (harga beli neto x jumlah)
ALTER TABLE receipts ADD COLUMN discount_kind TEXT CHECK (discount_kind IN ('amount','percent'));
ALTER TABLE receipts ADD COLUMN discount_value INTEGER NOT NULL DEFAULT 0;    -- amount: rupiah; percent: basis poin (2,5% = 250)
ALTER TABLE receipts ADD COLUMN discount_amount INTEGER NOT NULL DEFAULT 0;   -- rupiah hasil hitung
ALTER TABLE receipts ADD COLUMN vat_amount INTEGER NOT NULL DEFAULT 0;        -- PPN rupiah sesuai nota
UPDATE receipts SET subtotal = total;

-- receipt_items.total tetap = qty x unit_price (sebelum diskon nota & PPN).
ALTER TABLE receipt_items ADD COLUMN vat_applicable INTEGER NOT NULL DEFAULT 1; -- tanda kena PPN di nota ini
ALTER TABLE receipt_items ADD COLUMN discount_alloc INTEGER NOT NULL DEFAULT 0; -- bagian diskon nota
ALTER TABLE receipt_items ADD COLUMN vat_alloc INTEGER NOT NULL DEFAULT 0;      -- bagian PPN nota
ALTER TABLE receipt_items ADD COLUMN net_total INTEGER NOT NULL DEFAULT 0;      -- total - discount_alloc + vat_alloc = nilai batch
UPDATE receipt_items SET net_total = total;

-- ---------- Penjualan ----------
ALTER TABLE products ADD COLUMN vat_taxable INTEGER NOT NULL DEFAULT 1;        -- kena PPN penjualan (juga default tanda di barang datang)

-- sale_items.net tetap = nilai SEBELUM PPN (dasar laba kotor). Yang dibayar per baris = net + vat_amount.
ALTER TABLE sale_items ADD COLUMN vat_rate_bp INTEGER NOT NULL DEFAULT 0;      -- tarif saat transaksi (0 = tidak kena / PPN nonaktif)
ALTER TABLE sale_items ADD COLUMN vat_amount INTEGER NOT NULL DEFAULT 0;

-- sales.total = total dibayar TERMASUK PPN.
ALTER TABLE sales ADD COLUMN vat_amount INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sales ADD COLUMN vat_rate_bp INTEGER NOT NULL DEFAULT 0;

-- customer_return_items.amount = refund TERMASUK PPN; vat_amount = bagian PPN-nya.
ALTER TABLE customer_return_items ADD COLUMN vat_amount INTEGER NOT NULL DEFAULT 0;

INSERT INTO settings (key, value) VALUES
    ('vat_enabled', '0'),       -- PPN penjualan aktif (1) / nonaktif (0)
    ('vat_rate_bp', '1100'),    -- tarif dalam basis poin (11% = 1100), diatur Admin
    ('vat_label', 'PPN');       -- teks di struk

-- +goose Down
DELETE FROM settings WHERE key IN ('vat_enabled', 'vat_rate_bp', 'vat_label');
ALTER TABLE customer_return_items DROP COLUMN vat_amount;
ALTER TABLE sales DROP COLUMN vat_rate_bp;
ALTER TABLE sales DROP COLUMN vat_amount;
ALTER TABLE sale_items DROP COLUMN vat_amount;
ALTER TABLE sale_items DROP COLUMN vat_rate_bp;
ALTER TABLE products DROP COLUMN vat_taxable;
ALTER TABLE receipt_items DROP COLUMN net_total;
ALTER TABLE receipt_items DROP COLUMN vat_alloc;
ALTER TABLE receipt_items DROP COLUMN discount_alloc;
ALTER TABLE receipt_items DROP COLUMN vat_applicable;
ALTER TABLE receipts DROP COLUMN vat_amount;
ALTER TABLE receipts DROP COLUMN discount_amount;
ALTER TABLE receipts DROP COLUMN discount_value;
ALTER TABLE receipts DROP COLUMN discount_kind;
ALTER TABLE receipts DROP COLUMN subtotal;
