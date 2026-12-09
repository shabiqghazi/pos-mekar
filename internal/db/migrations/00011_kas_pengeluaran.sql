-- +goose Up
-- POS Mekar v1.2.0: buku kas (pengeluaran & kas masuk lain), biaya rutin bulanan,
-- kas keluar/masuk dari kasir saat shift. Rancangan: docs/02-system/17-kas-dan-laba-rugi.md. Di atas 00001-00010.

-- Kategori kas. kind menentukan arah dan apakah ikut laba rugi:
--   expense = biaya usaha (keluar, mengurangi laba)
--   income  = pendapatan lain (masuk, menambah laba)
--   capital = setoran modal (masuk, TIDAK masuk laba rugi)
--   drawing = prive / ambil pribadi (keluar, TIDAK masuk laba rugi)
CREATE TABLE cash_categories (
    id         INTEGER PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE COLLATE NOCASE,
    kind       TEXT NOT NULL CHECK (kind IN ('expense','income','capital','drawing')),
    sort       INTEGER NOT NULL DEFAULT 100,
    active     INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
INSERT INTO cash_categories (name, kind, sort) VALUES
    ('Listrik', 'expense', 10), ('Air', 'expense', 11), ('Pulsa & internet', 'expense', 12), ('Gaji', 'expense', 13), ('Sewa', 'expense', 14),
    ('Plastik & kemasan', 'expense', 15), ('Perbaikan', 'expense', 16), ('Transportasi', 'expense', 17), ('Lain-lain', 'expense', 99),
    ('Pendapatan lain', 'income', 50), ('Setoran modal', 'capital', 60), ('Prive (ambil pribadi)', 'drawing', 70);

-- Biaya rutin bulanan (pengingat). amount = perkiraan, boleh diubah saat dicatat.
CREATE TABLE cash_recurring (
    id          INTEGER PRIMARY KEY,
    name        TEXT NOT NULL,
    category_id INTEGER NOT NULL REFERENCES cash_categories(id),
    amount      INTEGER NOT NULL CHECK (amount >= 0),
    source      TEXT NOT NULL CHECK (source IN ('drawer','safe','bank')),
    due_day     INTEGER NOT NULL CHECK (due_day BETWEEN 1 AND 28),
    note        TEXT,
    active      INTEGER NOT NULL DEFAULT 1,
    created_at  TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);

-- Buku kas. Satu baris = satu uang masuk/keluar di luar penjualan & pembelian.
-- source: drawer = laci kasir (wajib terikat shift terbuka, ikut hitung laci),
--         safe = kas toko / brankas, bank = rekening.
CREATE TABLE cash_txns (
    id            INTEGER PRIMARY KEY,
    number        TEXT NOT NULL UNIQUE,                 -- KK-20261209-001 (keluar) / KM-20261209-001 (masuk)
    txn_date      TEXT NOT NULL,                        -- YYYY-MM-DD (tanggal di nota / buku)
    direction     TEXT NOT NULL CHECK (direction IN ('in','out')),
    category_id   INTEGER NOT NULL REFERENCES cash_categories(id),
    amount        INTEGER NOT NULL CHECK (amount > 0),
    source        TEXT NOT NULL CHECK (source IN ('drawer','safe','bank')),
    note          TEXT,
    photo         TEXT,                                 -- nama file lampiran di data/lampiran/
    shift_id      INTEGER REFERENCES shifts(id),        -- terisi jika source = drawer
    recurring_id  INTEGER REFERENCES cash_recurring(id),
    app           TEXT NOT NULL DEFAULT 'admin' CHECK (app IN ('admin','kasir')),
    station_id    INTEGER REFERENCES stations(id),
    user_id       INTEGER NOT NULL REFERENCES users(id),
    status        TEXT NOT NULL DEFAULT 'posted' CHECK (status IN ('posted','cancelled')),
    cancel_reason TEXT,
    cancelled_by  INTEGER REFERENCES users(id),
    cancelled_at  TEXT,
    created_at    TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE INDEX idx_cash_txns_date ON cash_txns(txn_date);
CREATE INDEX idx_cash_txns_shift ON cash_txns(shift_id);
CREATE INDEX idx_cash_txns_recurring ON cash_txns(recurring_id, txn_date);

-- +goose Down
DROP TABLE cash_txns;
DROP TABLE cash_recurring;
DROP TABLE cash_categories;
