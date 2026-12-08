// Stok: daftar barang, riwayat per barang, dan koin permainan (03-layar-admin §8d). Versi Preact.
import { useEffect, useRef, useState } from 'preact/hooks';
import { html, Button, Segmented, toast, num, rupiah, PageHead, LinkButton, BackLink, DataTable, Pager, Card, useLoad, useDebounced, Badge, SearchBox, FormDialog, failMsg, StockText, stockPlain } from '../ui.js';
import { api, can, go, costText } from '../lib.js';
import { dateShort, dateTime, clock } from '../../shared/format.js';

const MOVE = { sale: 'Terjual', sale_void: 'Batal', receipt: 'Barang datang', customer_return: 'Retur pembeli', purchase: 'Barang datang', opening: 'Stok awal', damage: 'Barang keluar', supplier_return: 'Retur ke supplier',
  supplier_exchange_in: 'Pengganti retur', adjust_value: 'Penyesuaian nilai', receipt_cancel: 'Nota dibatalkan', correction: 'Koreksi',
  ingredient_open: 'Buka bahan', ingredient_open_cancel: 'Buka bahan dibatalkan', coin_in: 'Koin datang', coin_count: 'Hitung koin' };

const stockState = { filter: '', q: '' };
let stockTab = 'goods';

function GoodsTab() {
  const [filter, setFilter] = useState(stockState.filter);
  const [q, setQ] = useState(stockState.q);
  const dq = useDebounced(q.trim(), 250);
  const [page, setPage] = useState(1);
  useEffect(() => { setPage(1); }, [filter, dq]);
  stockState.filter = filter; stockState.q = dq;
  const [st] = useLoad(() => api.get(`/admin/stock?filter=${filter}&q=${encodeURIComponent(dq)}&per_page=50&page=${page}`), [filter, dq, page]);
  const cols = [{ key: 'name', label: 'Barang', render: (x) => html`<b>${x.name}</b> <span class="text-sm text-ink-3">${x.code || ''}</span>` }, { key: 'category', label: 'Kategori' },
    { key: 'stock_qty', label: 'Stok', num: true, render: (x) => html`<span class=${x.stock_qty < 0 ? 'font-bold text-danger' : ''}><${StockText} qty=${x.stock_qty} base=${x.base_unit} bigFactor=${x.big_factor} bigUnit=${x.big_unit} /></span>` },
    { key: 'min_stock', label: 'Batas menipis', num: true, render: (x) => (x.min_stock == null ? '-' : num(x.min_stock)) },
    { key: 'value_c', label: 'Nilai stok', num: true, render: (x) => costText(x.value_c) }];
  return html`<div class="grid gap-3">
    <div class="flex flex-wrap items-center gap-3"><${SearchBox} value=${q} onInput=${setQ} placeholder="Cari barang" /><span id="sg"><${Segmented} items=${[['', 'Semua'], ['low', 'Menipis'], ['negative', 'Minus'], ['empty', 'Habis']]} value=${filter} onChange=${setFilter} /></span></div>
    ${st.err ? html`<div class="msg msg-err">${st.err}</div>` : st.data && html`<${DataTable} id="t" cols=${cols} rows=${st.data.items} pageSize=${0} onRow=${(x) => go('#/stock/' + x.id)} empty="Tidak ada barang."
      rowClass=${(x) => (x.stock_qty < 0 ? 'bad' : x.min_stock != null && x.stock_qty <= x.min_stock ? 'warn' : '')} />
      <${Pager} total=${st.data.total} page=${page} per=${50} onPage=${setPage} />`}</div>`;
}

// ---------------- Koin permainan ----------------
function lostBadge(n) {
  if (!n) return html`<${Badge} kind="ok">COCOK<//>`;
  return n > 0 ? html`<${Badge} kind="warn">${num(n)} hilang<//>` : html`<${Badge} kind="promo">lebih ${num(-n)}<//>`;
}
const lostText = (n) => (!n ? 'cocok' : n > 0 ? `hilang ${num(n)} koin` : `lebih ${num(-n)} koin`);

function CountDialog({ p, onClose, onDone }) {
  const [v, setV] = useState('');
  const [note, setNote] = useState('');
  const [res, setRes] = useState(null);
  const [busy, setBusy] = useState(false);
  const ref = useRef();
  useEffect(() => { setTimeout(() => ref.current && ref.current.focus(), 0); }, []);
  const save = async () => {
    if (v === '') { toast('Isi jumlah koin hasil hitung', 'err'); return; }
    setBusy(true);
    try { setRes(await api.post('/admin/coin-counts', { product_id: p.id, counted_qty: +v, note: note.trim() })); onDone(false); } catch (e) { failMsg(e); setBusy(false); }
  };
  return html`<${FormDialog} title=${'Hitung koin · ' + p.name} onClose=${() => (res ? onDone(true) : onClose())} onOk=${() => (res ? onDone(true) : save())} okLabel=${res ? 'Selesai' : 'Simpan hasil hitung'} busy=${busy && !res}>
    <div class="grid gap-4">
      <label class="field"><span>Jumlah koin hasil hitung</span><input ref=${ref} name="n" class="input h-[64px] text-center text-[28px] font-bold" inputmode="numeric" disabled=${!!res} value=${v} onInput=${(e) => setV(e.target.value.replace(/\D/g, ''))} /></label>
      <label class="field"><span>Catatan (boleh kosong)</span><input name="note" class="input" disabled=${!!res} value=${note} onInput=${(e) => setNote(e.target.value)} /></label>
      ${res && html`<div id="res" class=${'msg ' + (res.lost_qty > 0 ? 'msg-warn' : res.lost_qty < 0 ? 'msg-info' : 'msg-ok')}>Sistem ${num(res.system_qty)} · Hitung ${num(res.counted_qty)} · <b>${res.lost_qty > 0 ? `Hilang ${num(res.lost_qty)} koin` : res.lost_qty < 0 ? `Lebih ${num(-res.lost_qty)} koin` : 'Cocok'}</b></div>`}
    </div><//>`;
}

function CoinsTab() {
  const [ver, setVer] = useState(0);
  const [dlg, setDlg] = useState(null);
  const [pg, setPg] = useState(1);
  const [st] = useLoad(() => Promise.all([api.get('/admin/coins'), api.get('/admin/coin-counts?page=' + pg)]), [ver, pg]);
  if (st.err) return html`<div class="msg msg-err">${st.err}</div>`;
  if (!st.data) return null;
  const [c, h] = st.data;
  if (!c.items.length) return html`<${Card}><div class="text-ink-3">Belum ada produk koin permainan. Buat di menu Barang dengan jenis <b>Koin permainan</b>.</div><//>`;
  const cols = [{ key: 'created_at', label: 'Tanggal', nowrap: 1, render: (x) => dateTime(x.created_at) }, { key: 'name', label: 'Koin' }, { key: 'user', label: 'Petugas' },
    { key: 'system_qty', label: 'Di aplikasi', int: true }, { key: 'counted_qty', label: 'Hasil hitung', int: true }, { key: 'lost_qty', label: 'Koin hilang', num: true, render: (x) => lostBadge(x.lost_qty) }, { key: 'note', label: 'Catatan' }];
  return html`<div class="grid gap-4">
    <div class="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">${c.items.map((p) => html`<div class="card grid gap-1">
      <div class="text-sm font-semibold text-ink-3">${p.name}${!p.active && html` <${Badge}>NONAKTIF<//>`}</div>
      <div class="text-[26px] font-bold leading-tight tabular-nums">${num(p.stock_qty)} koin</div>
      <div class="text-sm text-ink-3">${p.last_count_at ? `dihitung ${dateShort(p.last_count_at)} ${clock(p.last_count_at)}${p.last_lost ? ' · ' + lostText(p.last_lost) : ''}` : 'belum pernah dihitung'}</div>
      ${can('coin.count') && html`<div class="mt-3"><${Button} variant="primary" data-count=${p.id} onClick=${() => setDlg(p)}>Hitung koin<//></div>`}</div>`)}</div>
    <h2 class="text-base font-bold">Riwayat hitung koin</h2>
    <${DataTable} id="ch" pageSize=${0} cols=${cols} rows=${h.items} empty="Belum ada hitung koin." />
    <${Pager} total=${h.total} page=${pg} per=${50} onPage=${setPg} />
    ${dlg && html`<${CountDialog} p=${dlg} onClose=${() => setDlg(null)} onDone=${(close) => { setVer((v) => v + 1); if (close) setDlg(null); }} />`}</div>`;
}

function Movements({ id }) {
  const [st] = useLoad(() => Promise.all([api.get('/admin/products/' + id), api.get(`/admin/stock/${id}/movements`)]), [id]);
  if (st.err) return html`<div class="msg msg-err">${st.err}</div>`;
  if (!st.data) return null;
  const [p, rows] = st.data;
  const cols = [{ key: 'created_at', label: 'Waktu', nowrap: 1, render: (x) => dateTime(x.created_at) }, { key: 'type', label: 'Jenis', render: (x) => MOVE[x.type] || x.type },
    { key: 'qty_change', label: 'Masuk/keluar', num: true, render: (x) => html`<b class=${x.qty_change < 0 ? 'text-danger' : 'text-primary'}>${x.qty_change > 0 ? '+' : ''}${num(x.qty_change)}</b>` },
    { key: 'value', label: 'Nilai', money: true }, { key: 'reason', label: 'Keterangan' }, { key: 'user', label: 'Oleh' }];
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title=${'Riwayat stok · ' + p.name} sub=${'Stok sekarang ' + stockPlain(p.stock_qty, p.base_unit)}><${BackLink} href="#/stock" /><${LinkButton} href=${'#/products/' + id} size="sm">Data barang<//><//>
    <${DataTable} id="t" cols=${cols} rows=${rows} empty="Belum ada pergerakan stok." /></div>`;
}

export function StockPage({ args = [] }) {
  const [tab, setTab] = useState(() => (args[0] === 'coins' ? 'coins' : stockTab));
  if (args[0] && args[0] !== 'coins') return html`<${Movements} id=${+args[0]} key=${args[0]} />`;
  const pick = (v) => { stockTab = v; setTab(v); };
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Stok" tip="Stok dalam satuan terkecil. Nilai stok memakai harga beli terakhir.">${can('report.view') && html`<${LinkButton} href="#/reports/stock">Laporan stok<//>`}<//>
    <div class="mb-4" id="stabs"><${Segmented} items=${[['goods', 'Barang'], ['coins', 'Koin permainan']]} value=${tab} onChange=${pick} /></div>
    ${tab === 'coins' ? html`<${CoinsTab} />` : html`<${GoodsTab} />`}</div>`;
}
