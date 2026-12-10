-- +goose Up
-- POS Mekar v1.3.0: laporan keuangan akuntansi (Laba Rugi, Perubahan Ekuitas, Neraca).
-- Rancangan: docs/02-system/18-laporan-keuangan.md. Di atas 00001-00011.
-- Jurnal transaksi harian TIDAK disimpan: dibentuk dari data transaksi saat laporan dibuat
-- (penjualan, retur, barang datang, buku kas, dst). Yang disimpan hanya saldo awal,
-- aset tetap, jurnal umum (koreksi), dan tanggal tutup buku (settings.books_locked_until).

-- Waktu pembatalan barang datang (sebelumnya hanya ada di stock_movements).
ALTER TABLE receipts ADD COLUMN cancelled_at TEXT;
UPDATE receipts SET cancelled_at = (SELECT MIN(m.created_at) FROM stock_movements m JOIN receipt_items ri ON m.ref_table = 'receipt_items' AND m.ref_id = ri.id
    WHERE m.type = 'receipt_cancel' AND ri.receipt_id = receipts.id) WHERE status = 'cancelled';
UPDATE receipts SET cancelled_at = created_at WHERE status = 'cancelled' AND cancelled_at IS NULL;

-- Saldo awal (satu baris). opened_at = saat disimpan: transaksi SETELAH saat itu masuk jurnal.
-- Piutang, persediaan, dan utang usaha diisi otomatis dari data saat disimpan.
CREATE TABLE acct_opening (
    id          INTEGER PRIMARY KEY CHECK (id = 1),
    opened_at   TEXT NOT NULL,
    cash        INTEGER NOT NULL DEFAULT 0,   -- kas laci + brankas
    cash_drawer INTEGER NOT NULL DEFAULT 0,
    cash_safe   INTEGER NOT NULL DEFAULT 0,
    bank        INTEGER NOT NULL DEFAULT 0,
    receivable  INTEGER NOT NULL DEFAULT 0,   -- utang pembeli belum lunas
    inventory   INTEGER NOT NULL DEFAULT 0,   -- nilai stok FIFO
    payable     INTEGER NOT NULL DEFAULT 0,   -- utang supplier belum lunas
    other_liab  INTEGER NOT NULL DEFAULT 0,   -- utang lain-lain (diisi)
    donations   INTEGER NOT NULL DEFAULT 0,   -- titipan donasi belum disalurkan (diisi)
    equity      INTEGER NOT NULL DEFAULT 0,   -- modal awal = aset - liabilitas
    note        TEXT,
    user_id     INTEGER NOT NULL REFERENCES users(id),
    created_at  TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);

-- Aset tetap (peralatan & perlengkapan toko). Penyusutan garis lurus per bulan.
-- source: opening = bagian saldo awal; safe/bank = dibeli setelah saldo awal.
CREATE TABLE fixed_assets (
    id              INTEGER PRIMARY KEY,
    number          TEXT NOT NULL UNIQUE,         -- AT-001
    name            TEXT NOT NULL,
    acquired_date   TEXT NOT NULL,                -- YYYY-MM-DD
    cost            INTEGER NOT NULL CHECK (cost > 0),
    salvage         INTEGER NOT NULL DEFAULT 0 CHECK (salvage >= 0),
    useful_months   INTEGER NOT NULL CHECK (useful_months BETWEEN 1 AND 600),
    opening_accum   INTEGER NOT NULL DEFAULT 0 CHECK (opening_accum >= 0), -- akumulasi s.d. saldo awal
    source          TEXT NOT NULL CHECK (source IN ('opening','safe','bank')),
    note            TEXT,
    status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','disposed','cancelled')),
    disposed_date   TEXT,
    disposed_value  INTEGER NOT NULL DEFAULT 0,   -- uang hasil jual (0 = dibuang)
    disposed_source TEXT CHECK (disposed_source IN ('safe','bank')),
    disposed_note   TEXT,
    user_id         INTEGER NOT NULL REFERENCES users(id),
    created_at      TEXT NOT NULL DEFAULT (datetime('now','localtime')),
    cancelled_at    TEXT
);

-- Jurnal umum (koreksi & transaksi yang tidak punya menu, mis. bayar PPN, salurkan donasi).
CREATE TABLE journals (
    id            INTEGER PRIMARY KEY,
    number        TEXT NOT NULL UNIQUE,           -- JU-20261209-001
    jdate         TEXT NOT NULL,                  -- YYYY-MM-DD
    memo          TEXT NOT NULL,
    status        TEXT NOT NULL DEFAULT 'posted' CHECK (status IN ('posted','cancelled')),
    cancel_reason TEXT,
    cancelled_by  INTEGER REFERENCES users(id),
    cancelled_at  TEXT,
    user_id       INTEGER NOT NULL REFERENCES users(id),
    created_at    TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE INDEX idx_journals_date ON journals(jdate);
CREATE TABLE journal_lines (
    id           INTEGER PRIMARY KEY,
    journal_id   INTEGER NOT NULL REFERENCES journals(id),
    line_no      INTEGER NOT NULL,
    account_code TEXT NOT NULL,
    debit        INTEGER NOT NULL DEFAULT 0 CHECK (debit >= 0),
    credit       INTEGER NOT NULL DEFAULT 0 CHECK (credit >= 0),
    note         TEXT,
    UNIQUE (journal_id, line_no)
);

-- Indeks waktu untuk jurnal otomatis.
CREATE INDEX IF NOT EXISTS idx_receipts_created ON receipts(created_at);
CREATE INDEX IF NOT EXISTS idx_movements_created ON stock_movements(created_at);
CREATE INDEX IF NOT EXISTS idx_supplier_payments_created ON supplier_payments(created_at);
CREATE INDEX IF NOT EXISTS idx_donations_voided ON donations(voided_at) WHERE voided_at IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_shifts_closed ON shifts(closed_at) WHERE closed_at IS NOT NULL;

INSERT INTO settings (key, value) VALUES ('books_locked_until', '');

-- +goose Down
DELETE FROM settings WHERE key = 'books_locked_until';
DROP INDEX IF EXISTS idx_shifts_closed;
DROP INDEX IF EXISTS idx_donations_voided;
DROP INDEX IF EXISTS idx_supplier_payments_created;
DROP INDEX IF EXISTS idx_movements_created;
DROP INDEX IF EXISTS idx_receipts_created;
DROP TABLE journal_lines;
DROP TABLE journals;
DROP TABLE fixed_assets;
DROP TABLE acct_opening;
ALTER TABLE receipts DROP COLUMN cancelled_at;
