-- +goose Up
-- Sumber: docs/02-system/skema-tahap1.sql v1.3 (System Analyst, 5 Des 2026). Belum ada data toko,
-- jadi file ini diganti utuh mengikuti SA; hapus data\posmekar.db uji lama sebelum menjalankan.
-- POS Mekar: skema database tahap 1 (usulan System Analyst, 5 Des 2026)
-- Target: SQLite 3.39 (modernc.org/sqlite v1.18.2). Dipakai Developer sebagai
-- isi baru internal/db/migrations/00001_init.sql (lihat 07-perubahan-kode.md).
-- Konvensi: uang INTEGER rupiah; *_cost_c = INTEGER sen (1 rupiah = 100);
-- jumlah stok INTEGER satuan dasar; waktu TEXT 'YYYY-MM-DD HH:MM:SS' lokal.

-- ===================== Sistem =====================
CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE users (
    id            INTEGER PRIMARY KEY,
    username      TEXT NOT NULL UNIQUE COLLATE NOCASE,
    full_name     TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    role          TEXT NOT NULL CHECK (role IN ('admin','supervisi','gudang','kasir')),
    active        INTEGER NOT NULL DEFAULT 1,
    failed_logins INTEGER NOT NULL DEFAULT 0,
    locked_until  TEXT,
    created_at    TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);

CREATE TABLE stations (
    id           INTEGER PRIMARY KEY,
    code         TEXT NOT NULL UNIQUE COLLATE NOCASE,   -- dipakai di nomor struk
    name         TEXT NOT NULL,
    printer_name TEXT,                                  -- nama printer Windows di stasiun itu
    paper_mm     INTEGER NOT NULL DEFAULT 58 CHECK (paper_mm IN (58,80)),
    active       INTEGER NOT NULL DEFAULT 1,
    last_seen    TEXT,
    last_ip      TEXT,
    created_at   TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);

CREATE TABLE sessions (
    token      TEXT PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users(id),
    station_id INTEGER REFERENCES stations(id),
    app        TEXT NOT NULL CHECK (app IN ('kasir','admin')),
    created_at TEXT NOT NULL DEFAULT (datetime('now','localtime')),
    last_seen  TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE INDEX idx_sessions_user ON sessions(user_id);

-- Penomoran dokumen tanpa COUNT(*): key contoh 'sale:K1:20261205', 'return:20261205'
CREATE TABLE counters (
    key   TEXT PRIMARY KEY,
    value INTEGER NOT NULL
);

CREATE TABLE audit_log (
    id         INTEGER PRIMARY KEY,
    at         TEXT NOT NULL DEFAULT (datetime('now','localtime')),
    user_id    INTEGER REFERENCES users(id),
    station_id INTEGER REFERENCES stations(id),
    action     TEXT NOT NULL,        -- contoh: product.price_change, sale.void, sale.reprint
    entity     TEXT NOT NULL,        -- nama tabel
    entity_id  INTEGER,
    data       TEXT                  -- JSON: nilai lama/baru, alasan
);
CREATE INDEX idx_audit_entity ON audit_log(entity, entity_id);
CREATE INDEX idx_audit_at ON audit_log(at);

-- ===================== Barang =====================
CREATE TABLE categories (
    id   INTEGER PRIMARY KEY,
    name TEXT NOT NULL UNIQUE COLLATE NOCASE
);

CREATE TABLE products (
    id            INTEGER PRIMARY KEY,
    code          TEXT UNIQUE COLLATE NOCASE,   -- kode barang internal (dipakai impor), opsional
    name          TEXT NOT NULL,
    search_name   TEXT NOT NULL,                -- lower(name) untuk pencarian
    category_id   INTEGER REFERENCES categories(id),
    base_unit     TEXT NOT NULL DEFAULT 'pcs',  -- nama satuan dasar (stok dihitung dalam satuan ini)
    price_mode    TEXT NOT NULL DEFAULT 'fixed' CHECK (price_mode IN ('fixed','open')), -- open = harga diisi kasir
    track_stock   INTEGER NOT NULL DEFAULT 1,   -- semua barang 1 (termasuk harga diisi kasir, P1); 0 disiapkan untuk jasa/PPOB nanti
    ref_cost_c    INTEGER NOT NULL DEFAULT 0,   -- harga beli acuan per satuan dasar (sen)
    last_cost_c   INTEGER,                      -- harga beli kedatangan terakhir per satuan dasar (sen)
    stock_qty     INTEGER NOT NULL DEFAULT 0,   -- cache: boleh minus
    min_stock     INTEGER,                      -- batas stok menipis (satuan dasar), NULL = tanpa peringatan
    active        INTEGER NOT NULL DEFAULT 1,
    created_at    TEXT NOT NULL DEFAULT (datetime('now','localtime')),
    updated_at    TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE INDEX idx_products_search ON products(search_name);

-- Satuan jual: pcs, dus, renceng... factor = isi dalam satuan dasar.
CREATE TABLE product_units (
    id           INTEGER PRIMARY KEY,
    product_id   INTEGER NOT NULL REFERENCES products(id),
    name         TEXT NOT NULL,
    factor       INTEGER NOT NULL CHECK (factor >= 1),
    price        INTEGER NOT NULL CHECK (price >= 0),  -- harga jual normal per satuan ini (0 untuk price_mode open)
    member_price INTEGER CHECK (member_price >= 0),    -- NULL = tidak ada harga member
    is_base      INTEGER NOT NULL DEFAULT 0,
    active       INTEGER NOT NULL DEFAULT 1,
    UNIQUE (product_id, name)
);
CREATE UNIQUE INDEX uq_product_units_base ON product_units(product_id) WHERE is_base = 1;

-- Semua barcode di satu tabel agar unik lintas satuan dan paket.
-- Satu satuan boleh punya beberapa barcode.
CREATE TABLE barcodes (
    code      TEXT PRIMARY KEY,
    unit_id   INTEGER REFERENCES product_units(id),
    bundle_id INTEGER REFERENCES bundles(id),
    CHECK ((unit_id IS NULL) <> (bundle_id IS NULL))
);
CREATE INDEX idx_barcodes_unit ON barcodes(unit_id);

-- ===================== Promo, paket, member =====================
-- type: period  = potongan per periode (discount_amount ATAU promo_price per satuan)
--       wholesale = harga grosir: min_qty -> promo_price (beberapa baris = beberapa tingkat)
--       bxgy    = beli buy_qty gratis free_qty (barang sama)
CREATE TABLE promotions (
    id              INTEGER PRIMARY KEY,
    type            TEXT NOT NULL CHECK (type IN ('period','wholesale','bxgy')),
    name            TEXT NOT NULL,
    unit_id         INTEGER NOT NULL REFERENCES product_units(id),
    starts_at       TEXT,            -- NULL = tanpa batas awal (grosir biasanya tanpa periode)
    ends_at         TEXT,            -- inklusif sampai 23:59:59 tanggal itu
    discount_amount INTEGER CHECK (discount_amount > 0),
    promo_price     INTEGER CHECK (promo_price >= 0),
    min_qty         INTEGER CHECK (min_qty >= 1),
    buy_qty         INTEGER CHECK (buy_qty >= 1),
    free_qty        INTEGER CHECK (free_qty >= 1),
    active          INTEGER NOT NULL DEFAULT 1,
    created_by      INTEGER REFERENCES users(id),
    created_at      TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE INDEX idx_promotions_unit ON promotions(unit_id, active);

CREATE TABLE bundles (
    id         INTEGER PRIMARY KEY,
    name       TEXT NOT NULL,
    price      INTEGER NOT NULL CHECK (price >= 0),   -- harga paket per set
    starts_at  TEXT,
    ends_at    TEXT,
    active     INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
-- Kode paket disimpan di tabel barcodes (bundle_id).
CREATE TABLE bundle_items (
    bundle_id INTEGER NOT NULL REFERENCES bundles(id),
    unit_id   INTEGER NOT NULL REFERENCES product_units(id),
    qty       INTEGER NOT NULL CHECK (qty >= 1),
    PRIMARY KEY (bundle_id, unit_id)
);

CREATE TABLE members (
    id         INTEGER PRIMARY KEY,
    name       TEXT NOT NULL,
    phone      TEXT NOT NULL UNIQUE,   -- dinormalisasi: hanya angka, awalan 62 -> 0
    active     INTEGER NOT NULL DEFAULT 1,
    created_by INTEGER REFERENCES users(id),
    created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);

-- Diskon member berdasarkan nilai belanja; hanya tingkat tertinggi yang tercapai.
CREATE TABLE member_tiers (
    id        INTEGER PRIMARY KEY,
    min_total INTEGER NOT NULL UNIQUE CHECK (min_total > 0),
    kind      TEXT NOT NULL CHECK (kind IN ('percent','amount')),
    value     INTEGER NOT NULL CHECK (value > 0),    -- percent: dalam basis poin (2% = 200); amount: rupiah
    active    INTEGER NOT NULL DEFAULT 1
);

-- ===================== Shift =====================
CREATE TABLE shifts (
    id            INTEGER PRIMARY KEY,
    station_id    INTEGER NOT NULL REFERENCES stations(id),
    user_id       INTEGER NOT NULL REFERENCES users(id),
    opened_at     TEXT NOT NULL DEFAULT (datetime('now','localtime')),
    opening_cash  INTEGER NOT NULL CHECK (opening_cash >= 0),
    closed_at     TEXT,
    closed_by     INTEGER REFERENCES users(id),   -- beda dari user_id jika tutup paksa
    first_counted_cash INTEGER,                   -- hitungan pertama (sebelum kasir melihat angka seharusnya)
    counted_at    TEXT,                           -- saat hitungan pertama diisi (shift mulai 'closing')
    counted_cash  INTEGER,                        -- hitungan akhir saat shift ditutup (boleh beda dari pertama)
    expected_cash INTEGER,                        -- dihitung SETELAH first_counted_cash diisi
    cash_diff     INTEGER,                        -- counted - expected
    summary       TEXT,                           -- JSON snapshot rekap saat tutup
    status        TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','closing','closed'))
);
CREATE UNIQUE INDEX uq_shift_open_station ON shifts(station_id) WHERE status <> 'closed';
CREATE UNIQUE INDEX uq_shift_open_user ON shifts(user_id) WHERE status <> 'closed';
CREATE INDEX idx_shifts_opened ON shifts(opened_at);

-- Semua uang masuk/keluar laci & non-tunai per shift (sumber rekap shift).
-- kind: sale, debt_payment, void_refund, return_refund, exchange_diff
CREATE TABLE cash_entries (
    id         INTEGER PRIMARY KEY,
    shift_id   INTEGER NOT NULL REFERENCES shifts(id),
    kind       TEXT NOT NULL,
    method     TEXT NOT NULL CHECK (method IN ('cash','qris','transfer')),
    amount     INTEGER NOT NULL,        -- + masuk, - keluar
    ref_table  TEXT NOT NULL,
    ref_id     INTEGER NOT NULL,
    created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE INDEX idx_cash_entries_shift ON cash_entries(shift_id);

-- ===================== Penjualan =====================
CREATE TABLE sales (
    id              INTEGER PRIMARY KEY,
    number          TEXT NOT NULL UNIQUE,          -- K1-20261205-0001
    station_id      INTEGER NOT NULL REFERENCES stations(id),
    shift_id        INTEGER NOT NULL REFERENCES shifts(id),
    user_id         INTEGER NOT NULL REFERENCES users(id),
    member_id       INTEGER REFERENCES members(id),
    member_name     TEXT,                          -- snapshot untuk struk
    gross_total     INTEGER NOT NULL,              -- jumlah harga normal
    promo_discount  INTEGER NOT NULL DEFAULT 0,    -- hemat dari promo/grosir/bxgy/paket/harga member
    member_discount INTEGER NOT NULL DEFAULT 0,    -- diskon tingkat belanja member
    total           INTEGER NOT NULL,              -- yang harus dibayar
    payment_method  TEXT NOT NULL CHECK (payment_method IN ('cash','qris','transfer','debt','exchange')),
    cash_received   INTEGER,                       -- hanya tunai
    change_amount   INTEGER NOT NULL DEFAULT 0,
    debt_customer   TEXT,                          -- nama pembeli jika utang
    source_return_id INTEGER REFERENCES customer_returns(id), -- penjualan hasil tukar barang
    status          TEXT NOT NULL DEFAULT 'completed' CHECK (status IN ('completed','void')),
    void_reason     TEXT,
    voided_by       INTEGER REFERENCES users(id),
    voided_shift_id INTEGER REFERENCES shifts(id),
    voided_at       TEXT,
    reprint_count   INTEGER NOT NULL DEFAULT 0,
    client_ref      TEXT UNIQUE,                   -- cegah dobel saat kirim ulang
    created_at      TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE INDEX idx_sales_created ON sales(created_at);
CREATE INDEX idx_sales_shift ON sales(shift_id);

CREATE TABLE sale_items (
    id              INTEGER PRIMARY KEY,
    sale_id         INTEGER NOT NULL REFERENCES sales(id),
    line_no         INTEGER NOT NULL,
    item_type       TEXT NOT NULL DEFAULT 'product',   -- nanti: 'ppob'
    product_id      INTEGER REFERENCES products(id),
    unit_id         INTEGER REFERENCES product_units(id),
    name            TEXT NOT NULL,                     -- snapshot
    unit_name       TEXT,
    factor          INTEGER NOT NULL DEFAULT 1,
    qty             INTEGER NOT NULL CHECK (qty > 0),  -- dalam satuan jual
    base_qty        INTEGER NOT NULL,                  -- qty * factor
    unit_price      INTEGER NOT NULL,                  -- harga normal per satuan jual (open_price: per price_per satuan dasar)
    open_price      INTEGER NOT NULL DEFAULT 0,        -- 1 = harga diisi kasir (05 §7): qty = gram/pcs dasar, factor = 1
    price_per       INTEGER,                           -- hanya open_price: isi satuan jual yang dipakai unit_price (mis. 1000 g per kg)
    gross           INTEGER NOT NULL,                  -- qty * unit_price
    promo_discount  INTEGER NOT NULL DEFAULT 0,
    member_discount INTEGER NOT NULL DEFAULT 0,        -- bagian alokasi diskon tingkat member
    net             INTEGER NOT NULL,                  -- gross - promo - member (dasar refund retur)
    bundle_id       INTEGER REFERENCES bundles(id),    -- jika (sebagian) masuk paket
    bundle_sets     INTEGER,                           -- jumlah set paket yang memakai baris ini
    pricing_note    TEXT,                              -- JSON: aturan yang dipakai (promo id, jenis)
    cogs            INTEGER NOT NULL DEFAULT 0,        -- HPP rupiah, diperbarui saat koreksi stok minus
    returned_qty    INTEGER NOT NULL DEFAULT 0,
    meta            TEXT,
    UNIQUE (sale_id, line_no)
);
CREATE INDEX idx_sale_items_product ON sale_items(product_id);

-- Tahap 1: satu baris, kecuali tukar barang (exchange_credit + selisih).
CREATE TABLE sale_payments (
    id        INTEGER PRIMARY KEY,
    sale_id   INTEGER NOT NULL REFERENCES sales(id),
    method    TEXT NOT NULL CHECK (method IN ('cash','qris','transfer','debt','exchange_credit')),
    amount    INTEGER NOT NULL,
    reference TEXT
);
CREATE INDEX idx_sale_payments_sale ON sale_payments(sale_id);

-- ===================== Utang pembeli =====================
CREATE TABLE customer_debts (
    id            INTEGER PRIMARY KEY,
    sale_id       INTEGER NOT NULL UNIQUE REFERENCES sales(id),
    customer_name TEXT NOT NULL,
    phone         TEXT,
    member_id     INTEGER REFERENCES members(id),
    amount        INTEGER NOT NULL,         -- sisa yang harus dilunasi (berkurang jika ada retur)
    original      INTEGER NOT NULL,
    status        TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','paid','void')),
    payment_id    INTEGER REFERENCES debt_payments(id),  -- pelunasan (penuh) yang menutupnya
    created_at    TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE INDEX idx_customer_debts_status ON customer_debts(status);

-- Satu pelunasan di kasir bisa menutup beberapa transaksi utang sekaligus,
-- masing-masing penuh (tafsiran desain 6b, disetujui SA).
CREATE TABLE debt_payments (
    id            INTEGER PRIMARY KEY,
    number        TEXT NOT NULL UNIQUE,     -- LN-K1-20261205-001
    shift_id      INTEGER NOT NULL REFERENCES shifts(id),
    station_id    INTEGER NOT NULL REFERENCES stations(id),
    user_id       INTEGER NOT NULL REFERENCES users(id),
    customer_name TEXT NOT NULL,
    total         INTEGER NOT NULL,
    method        TEXT NOT NULL CHECK (method IN ('cash','qris','transfer')),
    cash_received INTEGER,
    change_amount INTEGER NOT NULL DEFAULT 0,
    created_at    TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE INDEX idx_customer_debts_name ON customer_debts(customer_name COLLATE NOCASE);

-- ===================== Retur pembeli =====================
CREATE TABLE customer_returns (
    id            INTEGER PRIMARY KEY,
    number        TEXT NOT NULL UNIQUE,     -- RT-K1-20261205-001
    sale_id       INTEGER NOT NULL REFERENCES sales(id),
    shift_id      INTEGER NOT NULL REFERENCES shifts(id),
    station_id    INTEGER NOT NULL REFERENCES stations(id),
    user_id       INTEGER NOT NULL REFERENCES users(id),
    reason        TEXT NOT NULL,
    settlement    TEXT NOT NULL CHECK (settlement IN ('refund_cash','exchange','reduce_debt')),
    total         INTEGER NOT NULL,         -- nilai barang yang dikembalikan
    exchange_sale_id INTEGER REFERENCES sales(id),
    cash_out      INTEGER NOT NULL DEFAULT 0, -- uang tunai keluar dari laci
    created_at    TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE INDEX idx_customer_returns_sale ON customer_returns(sale_id);

CREATE TABLE customer_return_items (
    id           INTEGER PRIMARY KEY,
    return_id    INTEGER NOT NULL REFERENCES customer_returns(id),
    sale_item_id INTEGER NOT NULL REFERENCES sale_items(id),
    qty          INTEGER NOT NULL CHECK (qty > 0),   -- satuan jual
    base_qty     INTEGER NOT NULL,
    amount       INTEGER NOT NULL,                   -- nilai refund baris
    condition    TEXT NOT NULL CHECK (condition IN ('sellable','damaged')),
    cogs         INTEGER NOT NULL DEFAULT 0          -- HPP yang dibalik
);

-- ===================== Supplier & barang datang =====================
CREATE TABLE suppliers (
    id         INTEGER PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE COLLATE NOCASE,
    phone      TEXT,
    address    TEXT,
    note       TEXT,
    active     INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);

CREATE TABLE receipts (                       -- "Barang datang" sesuai nota supplier
    id           INTEGER PRIMARY KEY,
    number       TEXT NOT NULL UNIQUE,        -- BD-20261205-001
    supplier_id  INTEGER REFERENCES suppliers(id),   -- NULL untuk stok awal impor
    kind         TEXT NOT NULL DEFAULT 'purchase' CHECK (kind IN ('purchase','opening','supplier_exchange')),
    invoice_no   TEXT,
    invoice_date TEXT,
    total        INTEGER NOT NULL,
    payment      TEXT NOT NULL CHECK (payment IN ('paid','credit','none')), -- none: stok awal / tukar retur
    due_date     TEXT,
    note         TEXT,
    supplier_return_id INTEGER REFERENCES supplier_returns(id),
    user_id      INTEGER NOT NULL REFERENCES users(id),
    created_at   TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);

CREATE TABLE receipt_items (
    id          INTEGER PRIMARY KEY,
    receipt_id  INTEGER NOT NULL REFERENCES receipts(id),
    product_id  INTEGER NOT NULL REFERENCES products(id),
    unit_id     INTEGER REFERENCES product_units(id),
    qty         INTEGER NOT NULL CHECK (qty > 0),    -- satuan di nota
    factor      INTEGER NOT NULL DEFAULT 1,
    base_qty    INTEGER NOT NULL,
    unit_price  INTEGER NOT NULL,                    -- harga beli per satuan di nota (rupiah)
    total       INTEGER NOT NULL,
    expiry_date TEXT,                                -- opsional (peringatan: tahap 2)
    batch_id    INTEGER REFERENCES stock_batches(id)
);

-- Utang supplier = receipts dengan payment='credit'. Pembayaran boleh bertahap.
CREATE TABLE supplier_payments (
    id          INTEGER PRIMARY KEY,
    receipt_id  INTEGER NOT NULL REFERENCES receipts(id),
    amount      INTEGER NOT NULL CHECK (amount > 0),
    method      TEXT NOT NULL CHECK (method IN ('cash','transfer','return_offset')),
    supplier_return_id INTEGER REFERENCES supplier_returns(id),
    paid_at     TEXT NOT NULL,
    note        TEXT,
    user_id     INTEGER NOT NULL REFERENCES users(id),
    created_at  TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE INDEX idx_supplier_payments_receipt ON supplier_payments(receipt_id);

CREATE TABLE supplier_returns (
    id          INTEGER PRIMARY KEY,
    number      TEXT NOT NULL UNIQUE,         -- RS-20261205-001
    supplier_id INTEGER NOT NULL REFERENCES suppliers(id),
    reason      TEXT NOT NULL,
    settlement  TEXT NOT NULL CHECK (settlement IN ('money','offset_debt','exchange')),
    total_value INTEGER NOT NULL,             -- nilai dengan harga beli awal
    note        TEXT,
    user_id     INTEGER NOT NULL REFERENCES users(id),
    created_at  TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);

CREATE TABLE supplier_return_items (
    id          INTEGER PRIMARY KEY,
    return_id   INTEGER NOT NULL REFERENCES supplier_returns(id),
    product_id  INTEGER NOT NULL REFERENCES products(id),
    receipt_item_id INTEGER REFERENCES receipt_items(id),  -- kedatangan asal (harga beli awal)
    base_qty    INTEGER NOT NULL CHECK (base_qty > 0),
    unit_cost_c INTEGER NOT NULL,                          -- harga beli awal per satuan dasar
    value       INTEGER NOT NULL
);

-- ===================== Stok (FIFO) =====================
-- Satu batch per baris kedatangan / stok awal / kelebihan opname / pengganti retur.
CREATE TABLE stock_batches (
    id            INTEGER PRIMARY KEY,
    product_id    INTEGER NOT NULL REFERENCES products(id),
    source        TEXT NOT NULL CHECK (source IN ('receipt','opening','opname_surplus','supplier_exchange')),
    source_id     INTEGER,
    received_at   TEXT NOT NULL,
    qty_in        INTEGER NOT NULL CHECK (qty_in > 0),
    qty_remaining INTEGER NOT NULL CHECK (qty_remaining >= 0),
    unit_cost_c   INTEGER NOT NULL,
    expiry_date   TEXT
);
CREATE INDEX idx_batches_fifo ON stock_batches(product_id, received_at, id) WHERE qty_remaining > 0;

-- Ledger semua perubahan stok (jejak & laporan stok).
-- type: sale, sale_void, customer_return, receipt, supplier_return, supplier_exchange_in,
--       damage, opname, opening
CREATE TABLE stock_movements (
    id         INTEGER PRIMARY KEY,
    product_id INTEGER NOT NULL REFERENCES products(id),
    type       TEXT NOT NULL,
    qty_change INTEGER NOT NULL,          -- satuan dasar, + masuk, - keluar
    value      INTEGER NOT NULL DEFAULT 0,-- nilai rupiah (HPP), tanda sama dengan qty
    ref_table  TEXT NOT NULL,
    ref_id     INTEGER NOT NULL,
    reason     TEXT,                      -- wajib untuk damage: rusak/hilang/kedaluwarsa + catatan
    user_id    INTEGER REFERENCES users(id),
    created_at TEXT NOT NULL DEFAULT (datetime('now','localtime'))
);
CREATE INDEX idx_movements_product ON stock_movements(product_id, created_at);
CREATE INDEX idx_movements_ref ON stock_movements(ref_table, ref_id);

-- Pemakaian batch oleh barang keluar. batch_id NULL = keluar saat stok minus (sementara).
CREATE TABLE stock_consumptions (
    id          INTEGER PRIMARY KEY,
    movement_id INTEGER NOT NULL REFERENCES stock_movements(id),
    product_id  INTEGER NOT NULL REFERENCES products(id),
    batch_id    INTEGER REFERENCES stock_batches(id),
    qty         INTEGER NOT NULL CHECK (qty > 0),
    unit_cost_c INTEGER NOT NULL,
    pending     INTEGER NOT NULL DEFAULT 0,   -- 1 = menunggu koreksi kedatangan berikutnya
    corrected_at TEXT,
    original_cost_c INTEGER                   -- harga sementara sebelum koreksi
);
CREATE INDEX idx_consumptions_movement ON stock_consumptions(movement_id);
CREATE INDEX idx_consumptions_pending ON stock_consumptions(product_id, id) WHERE pending = 1;

-- Stok opname (tahap 2, tabel disiapkan)
CREATE TABLE stock_counts (
    id         INTEGER PRIMARY KEY,
    number     TEXT NOT NULL UNIQUE,
    note       TEXT,
    status     TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','posted')),
    user_id    INTEGER NOT NULL REFERENCES users(id),
    created_at TEXT NOT NULL DEFAULT (datetime('now','localtime')),
    posted_at  TEXT
);
CREATE TABLE stock_count_items (
    id          INTEGER PRIMARY KEY,
    count_id    INTEGER NOT NULL REFERENCES stock_counts(id),
    product_id  INTEGER NOT NULL REFERENCES products(id),
    system_qty  INTEGER NOT NULL,
    counted_qty INTEGER NOT NULL,
    UNIQUE (count_id, product_id)
);

-- ===================== Data awal =====================
INSERT INTO settings (key, value) VALUES
    ('store_name', 'Minimarket Mekar'),
    ('store_address', ''),
    ('store_phone', ''),
    ('receipt_footer', 'Terima kasih atas kunjungan Anda'),
    ('receipt_logo_png', ''),          -- base64, diunggah dari admin
    ('backup_extra_dir', ''),
    ('backup_keep', '30');
INSERT INTO stations (code, name) VALUES ('K1', 'Kasir 1'), ('K2', 'Kasir 2');

-- +goose Down
DROP TABLE stock_count_items;
DROP TABLE stock_counts;
DROP TABLE stock_consumptions;
DROP TABLE stock_movements;
DROP TABLE stock_batches;
DROP TABLE supplier_return_items;
DROP TABLE supplier_returns;
DROP TABLE supplier_payments;
DROP TABLE receipt_items;
DROP TABLE receipts;
DROP TABLE suppliers;
DROP TABLE customer_return_items;
DROP TABLE customer_returns;
DROP TABLE debt_payments;
DROP TABLE customer_debts;
DROP TABLE sale_payments;
DROP TABLE sale_items;
DROP TABLE sales;
DROP TABLE cash_entries;
DROP TABLE shifts;
DROP TABLE member_tiers;
DROP TABLE members;
DROP TABLE bundle_items;
DROP TABLE bundles;
DROP TABLE promotions;
DROP TABLE barcodes;
DROP TABLE product_units;
DROP TABLE products;
DROP TABLE categories;
DROP TABLE audit_log;
DROP TABLE counters;
DROP TABLE sessions;
DROP TABLE stations;
DROP TABLE users;
DROP TABLE settings;
