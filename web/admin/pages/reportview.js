// Laporan (submenu Laporan, 03-layar-admin §9, SA 11). Versi Preact.
import { useEffect, useState } from 'preact/hooks';
import { html, Icon, TA, Tip, RowActions, toast, num, rupiah, Pager, Segmented, PageHead, PeriodNav, DownloadButtons, useLoad, useDebounced, Badge, SearchBox, Check } from '../ui.js';
import { api, can, iso, takeGlobalQ, S } from '../lib.js';
import { dateTime } from '../../shared/format.js';
import { saleDialog } from './daily.js';
import { REPORTS, reportTitle } from '../app.js';

const SNAPSHOT = { stock: true, 'stock-idle': true, 'customer-debts': true, 'supplier-debts': true };
// Laporan yang diurutkan di server (Excel/PDF ikut urutan layar): kolom tabel pertama -> nama urutan server.
const SERVER_SORT = {
  'product-sales': { name: 'name', category: 'category', qty_text: 'qty', qty: 'qty', net: 'net', cogs: 'cogs', profit: 'profit', margin: 'margin', stock_text: 'stock' },
  'sales-by-cashier': { full_name: 'full_name', shifts: 'shifts', trx: 'trx', net: 'net', avg: 'avg', void_text: 'void_value', return_text: 'return_value', cash_diff: 'cash_diff' },
  'sales-by-member': { name: 'name', visits: 'visits', total: 'total', avg: 'avg', member_discount: 'member_discount', last_visit: 'last_visit' },
  transactions: { number: 'number', created_at: 'created_at', cashier: 'cashier', total: 'total' },
  'stock-idle': { name: 'name', category: 'category', value: 'value', last_sold: 'last_sold', last_received: 'last_received' },
};
const DEFAULT_SORT = { 'stock-idle': 'value', 'product-sales': 'net', 'sales-by-cashier': 'net', 'sales-by-member': 'total', transactions: 'created_at' };
const TEXT_SORT = { name: 1, category: 1, full_name: 1, last_visit: 1, number: 1, cashier: 1, last_sold: 1, last_received: 1 };
// Analisis penjualan: satu halaman, pilihan per kasir / jam / member / cara bayar.
const ANALYSIS = [['cashier', 'Per kasir'], ['hour', 'Per jam'], ['member', 'Per member'], ['payment', 'Per cara bayar']];
const IDLE_DAYS = [['30', '30 hari'], ['60', '60 hari'], ['90', '90 hari'], ['180', '180 hari']];
const saved = {};
// Laporan yang dibuka per bulan (Neraca & Neraca saldo per tanggal = harian).
const STMT_TITLE = { 'income-statement': 'Laporan Laba Rugi', 'equity-changes': 'Laporan Perubahan Ekuitas', 'balance-sheet': 'Neraca', 'trial-balance': 'Neraca Saldo' };
// Catatan penting laporan keuangan (periode sebelum saldo awal, selisih sistem) tampil di atas.
const TOP_NOTE = /saldo awal|^Perhatian/;
const MONTHLY = { 'product-sales': 1, 'income-statement': 1, 'equity-changes': 1 };

function fmt(v, kind) {
  if (v == null || v === '') return kind === 'money' || kind === 'int' ? '-' : '';
  if (kind === 'money') return rupiah(v);
  if (kind === 'int') return num(v);
  if (kind === 'pct') return typeof v === 'number' ? (Math.round(v * 10) / 10).toString().replace('.', ',') + '%' : String(v);
  return String(v);
}
const isNum = (k) => k === 'money' || k === 'int' || k === 'pct';

const CARD_ICON = { money: 'i-cash', int: 'i-cart', pct: 'i-chart', text: 'i-box' };
function StatCard({ c }) {
  return html`<div class="ta-stat card"><div class="flex items-start justify-between gap-2"><span class="ico grid h-12 w-12 place-items-center rounded-lg text-ink-2"><${Icon} name=${CARD_ICON[c.kind] || 'i-box'} size=${24} /></span>
    ${c.note && html`<span class="badge badge-muted max-w-[60%] text-right !rounded-lg">${c.note}</span>`}</div>
    <div class="mt-4 text-sm text-ink-3">${c.label}</div><div class="mt-1 text-[26px] font-bold leading-tight tabular-nums">${fmt(c.value, c.kind === 'text' ? 'text' : c.kind)}</div></div>`;
}

function Cell({ c, r }) {
  const v = r[c.key];
  if (c.key === 'name' && (r.kind_label === 'Racikan' || r.kind_label === 'Koin')) return html`<b>${v}</b> <${Badge}>${r.kind_label.toUpperCase()}<//>`;
  if (c.key === 'name' || c.key === 'full_name') return html`<b>${v}</b>`;
  if (c.key === 'state_label') return html`<${Badge} kind=${r.state === 'void' ? 'err' : r.state === 'completed' ? 'ok' : 'warn'}>${String(v).toUpperCase()}<//>`;
  if (c.key === 'number' && r.state) return html`<b>${v}</b>`;
  if (c.key === 'cash_diff' && v < 0) return html`<span class="font-bold text-danger">${fmt(v, c.kind)}</span>`;
  return fmt(v, c.kind);
}

const PER = 50;

// Laporan keuangan (Laba rugi, Neraca, dst.): gaya MYOB/Accurate. Judul tebal, akun menjorok,
// subtotal bergaris atas, total akhir bergaris ganda, angka minus dalam kurung.
const acctVal = (v) => (v == null || v === '' ? '' : v === 0 ? '-' : v < 0 ? '(' + num(-v) + ')' : num(v));
function StatementTable({ t, title, period }) {
  const money = t.columns.filter((c) => c.kind === 'money');
  const store = (S.info && S.info.store && S.info.store.name) || '';
  return html`<div class="card max-w-[860px] p-5" id="stmt">
    <div class="mb-4 border-b border-line pb-3 text-center"><div class="text-lg font-bold">${store}</div><div class="text-base font-bold uppercase tracking-wide">${title}</div><div class="text-sm text-ink-3">${period}</div></div>
    <table class="w-full text-[15px]"><tbody>
    ${(t.rows || []).map((r) => {
      const s = r._s;
      if (s === 's') return html`<tr><td colspan=${2 + money.length} class="h-3"></td></tr>`;
      if (s === 'h') return html`<tr data-s="h"><td colspan=${2 + money.length} class="pb-1 pt-2 font-bold">${r.name}</td></tr>`;
      const strong = s === 't' || s === 'g';
      return html`<tr data-s=${s} class=${s === 'a' ? 'hover:bg-select/40' : ''}>
        <td class="w-[90px] py-1 align-top tabular-nums text-ink-3">${r.code}</td>
        <td class=${'py-1 ' + (strong ? 'font-bold' : 'pl-6')}>${r.name}</td>
        ${money.map((c) => html`<td class=${'w-[180px] whitespace-nowrap py-1 text-right tabular-nums ' + (s === 'g' ? 'border-b-[3px] border-t border-double border-ink font-bold' : s === 't' ? 'border-t border-ink font-bold' : '')}>${acctVal(r[c.key])}</td>`)}</tr>`;
    })}</tbody></table></div>`;
}

// ss = {map, sort, dir, onSort}: urutan dari server; selain itu urut di layar.
function ReportTable({ t, ss, onPage }) {
  const [sort, setSort] = useState({ key: null, dir: 1 });
  const paged = (t.total_rows || 0) > (t.per_page || PER);
  let rows = (t.rows || []).slice();
  if (!ss && sort.key) {
    rows.sort((a, b) => {
      const x = a[sort.key]; const y = b[sort.key];
      if (typeof x === 'number' && typeof y === 'number') return (x - y) * sort.dir;
      return String(x == null ? '' : x).localeCompare(String(y == null ? '' : y), 'id') * sort.dir;
    });
  }
  const all = t.total_rows == null ? rows.length : t.total_rows;
  const cols = t.columns;
  const act = TA && t.key === 'trx';
  const click = (c) => {
    if (!ss && paged) return;
    if (ss) { const k = ss.map[c.key]; if (k) ss.onSort(k); return; }
    setSort((s) => (s.key === c.key ? { key: c.key, dir: -s.dir } : { key: c.key, dir: 1 }));
  };
  const arrow = (c) => {
    if (ss) {
      const k = ss.map[c.key];
      if (!k) return '';
      return k === ss.sort ? (ss.dir === 'desc' ? ' ▼' : ' ▲') : html` <span class="text-ink-3/60">↕</span>`;
    }
    return sort.key === c.key ? (sort.dir > 0 ? ' ▲' : ' ▼') : '';
  };
  const active = (c) => (ss ? ss.map[c.key] === ss.sort : sort.key === c.key);
  const clickable = (c) => (ss ? ss.map[c.key] : !paged);
  return html`<div>${t.title && html`<h2 class="mb-2 text-base font-bold">${t.title}</h2>`}
    <div class="tbl-wrap overflow-auto rounded-lg border border-line bg-paper shadow-1"><table class="tbl">
      <thead class="bg-canvas/60"><tr>${cols.map((c) => html`<th class=${(clickable(c) ? 'cursor-pointer select-none hover:text-ink ' : '') + (isNum(c.kind) ? 'text-right ' : '') + (active(c) ? 'text-primary' : '')}
        data-k=${c.key} onClick=${() => click(c)}>${c.label}${arrow(c)}</th>`)}${act && html`<th></th>`}</tr></thead>
      <tbody>${rows.length ? rows.map((r) => html`<tr class=${(r.name === 'Bukan member' ? 'bg-canvas/60 text-ink-2' : '') + (r.state === 'void' ? ' text-ink-3 line-through' : '') + (r.id && r.state ? ' cursor-pointer hover:bg-select/60' : '')} onClick=${r.id && r.state ? () => saleDialog(r.id) : null}>${cols.map((c) => html`<td class=${isNum(c.kind) ? 'whitespace-nowrap text-right tabular-nums' : ''}><${Cell} c=${c} r=${r} /></td>`)}${act && html`<td class="whitespace-nowrap text-right">${r.id && r.state ? html`<${RowActions} items=${[['Lihat', () => saleDialog(r.id)], can('pos.reprint') && ['Cetak ulang (PDF)', async () => { try { await api.download(`/admin/sales/${r.id}/receipt.pdf`, `Struk-${r.number}.pdf`); toast('Struk (PDF) diunduh, bertanda CETAK ULANG', 'ok'); } catch (x) { toast(x.message, 'err'); } }]]} />` : ''}</td>`}</tr>`)
        : html`<tr><td colspan=${cols.length + (act ? 1 : 0)} class="py-12 text-center text-ink-3">Tidak ada data pada periode ini.</td></tr>`}
      ${t.total && html`<tr class="bg-canvas/60 font-bold">${cols.map((c) => html`<td class=${'border-t-2 border-ink ' + (isNum(c.kind) ? 'whitespace-nowrap text-right tabular-nums' : '')}>${fmt(t.total[c.key], c.kind)}</td>`)}</tr>`}</tbody>
    </table></div>${paged && html`<${Pager} total=${all} page=${t.page || 1} per=${t.per_page || PER} onPage=${(n) => onPage(t.key, n)} />`}
    ${t.total && paged && html`<div class="mt-1 text-right text-sm text-ink-3">Baris Total dari semua ${num(all)} baris <${Tip} text=${'Baris Total dihitung dari semua ' + num(all) + ' baris, bukan hanya halaman ini.'} label="Baris Total" /></div>`}</div>`;
}

// Grafik batang tegak dari div: batang tertinggi berwarna utama, lainnya muda.
function BarChart({ c }) {
  const vals = (c.series[0] && c.series[0].values) || [];
  const max = Math.max(1, ...vals);
  return html`<div class="card" id="chart"><h2 class="mb-3 text-base font-bold">${c.title}</h2>
    <div class="flex h-[200px] items-end gap-2">${vals.map((v, i) => html`<div class="flex h-full min-w-0 flex-1 flex-col justify-end text-center">
      <span class="mb-1 text-xs tabular-nums text-ink-3">${num(v)}</span>
      <div class=${'rounded-t-sm transition-[height] duration-base ' + (v === max && v > 0 ? 'bg-primary' : 'bg-primary-soft')} data-bar=${v} style=${`height:${Math.round((v / max) * 160)}px`}></div></div>`)}</div>
    <div class="mt-1 flex gap-2">${c.labels.map((l) => html`<span class="min-w-0 flex-1 text-center text-xs text-ink-3">${l}</span>`)}</div></div>`;
}

function useOptions(path) {
  const [list, setList] = useState([]);
  useEffect(() => { if (!path) return; api.get(path).then((r) => setList(Array.isArray(r) ? r : (r.items || [])), () => setList([])); }, []);
  return list;
}

function Filters({ kind, st, set }) {
  const cats = useOptions('/admin/categories');
  const sups = useOptions('/admin/suppliers');
  const [text, setText] = useState(st.q || '');
  const dq = useDebounced(text.trim(), 300);
  useEffect(() => { if (dq !== (st.q || '')) set({ q: dq }); }, [dq]);
  const hasCat = kind === 'product-sales' || kind === 'receipts' || kind === 'stock' || kind === 'stock-idle';
  const users = useOptions(kind === 'transactions' ? '/admin/users' : '');
  const stations = useOptions(kind === 'transactions' ? '/admin/stations' : '');
  return html`<div class="mb-4 flex flex-wrap items-center gap-3" id="flt">
    ${kind === 'stock-idle' && html`<span class="text-sm text-ink-3">Tidak terjual sejak</span><span id="days"><${Segmented} items=${IDLE_DAYS} value=${st.days || '30'} onChange=${(v) => set({ days: v })} /></span>`}
    ${kind === 'receipts' && html`<select name="supplier_id" class="input h-ctl-sm w-auto" value=${st.supplier_id || ''} onChange=${(e) => set({ supplier_id: e.target.value })}>
      <option value="">Semua supplier</option>${sups.map((s) => html`<option value=${String(s.id)}>${s.name}</option>`)}</select>`}
    ${hasCat && html`<select name="category_id" class="input h-ctl-sm w-auto" value=${st.category_id || ''} onChange=${(e) => set({ category_id: e.target.value })}>
      <option value="">Semua kategori</option><option value="0">Tanpa kategori</option>${cats.map((c) => html`<option value=${String(c.id)}>${c.name}</option>`)}</select>`}
    ${kind === 'transactions' && html`${users.length > 0 && html`<select name="user_id" class="input h-ctl-sm w-auto" value=${st.user_id || ''} onChange=${(e) => set({ user_id: e.target.value })}>
      <option value="">Semua kasir</option>${users.map((u) => html`<option value=${String(u.id)}>${u.full_name}</option>`)}</select>`}
      ${stations.length > 0 && html`<select name="station_id" class="input h-ctl-sm w-auto" value=${st.station_id || ''} onChange=${(e) => set({ station_id: e.target.value })}>
      <option value="">Semua meja</option>${stations.map((u) => html`<option value=${String(u.id)}>${u.name}</option>`)}</select>`}
      <select name="method" class="input h-ctl-sm w-auto" value=${st.method || ''} onChange=${(e) => set({ method: e.target.value })}>
      <option value="">Semua cara bayar</option><option value="cash">Tunai</option><option value="qris">QRIS</option><option value="transfer">Transfer</option><option value="debt">Utang</option><option value="exchange">Tukar barang</option></select>
      <select name="state" class="input h-ctl-sm w-auto" value=${st.state || ''} onChange=${(e) => set({ state: e.target.value })}>
      <option value="">Semua status</option><option value="completed">Selesai</option><option value="void">Dibatalkan</option><option value="returned">Ada retur</option><option value="exchange">Tukar barang</option></select>`}
    <${SearchBox} value=${text} onInput=${setText} placeholder=${kind === 'transactions' ? 'Cari nomor struk, nama, atau HP' : kind === 'sales-by-member' ? 'Cari nama atau nomor HP' : 'Cari nama, kode, atau scan barcode'} />
    ${kind === 'product-sales' && html`<span id="by"><${Segmented} items=${[['product', 'Per barang'], ['unit', 'Per satuan']]} value=${st.by || 'product'} onChange=${(v) => set({ by: v })} /></span>
      <a href="#/reports/stock-idle" class="text-sm text-primary">Barang yang tidak laku? Lihat laporan Stok tidak laku</a>`}
  </div>`;
}

const FILTER_KINDS = { stock: 1, 'stock-idle': 1, 'product-sales': 1, receipts: 1, 'sales-by-member': 1, transactions: 1 };

function Report({ kind, head, headTitle }) {
  const title = headTitle || reportTitle(kind);
  const [st, setSt] = useState(() => { const g = takeGlobalQ(); if (g && saved[kind]) saved[kind].q = g; return saved[kind] || { period: MONTHLY[kind] ? 'month' : 'day', date: iso(new Date()), from: '', to: '', q: '', category_id: '', supplier_id: '', by: 'product', days: '30', sort: DEFAULT_SORT[kind] || '', dir: 'desc', q: g || '' }; });
  saved[kind] = st;
  const set = (p) => setSt((s) => ({ ...s, ...p }));
  const P = new URLSearchParams();
  if (SNAPSHOT[kind]) P.set('period', 'day');
  else {
    P.set('period', st.period);
    if (st.period === 'range') { P.set('from', st.from); P.set('to', st.to); } else P.set('date', st.date);
  }
  if (FILTER_KINDS[kind]) {
    if (st.q) P.set('q', st.q);
    if (st.category_id !== '' && kind !== 'sales-by-member') P.set('category_id', st.category_id);
    if (st.supplier_id && kind === 'receipts') P.set('supplier_id', st.supplier_id);
    if (kind === 'transactions') for (const k of ['user_id', 'station_id', 'method', 'state']) if (st[k]) P.set(k, st[k]);
  }
  if (kind === 'product-sales' && st.by === 'unit') P.set('by', 'unit');
  if (kind === 'stock-idle') P.set('days', st.days || '30');
  if (SERVER_SORT[kind]) { P.set('sort', st.sort); P.set('dir', st.dir); }
  const q = P.toString();
  const [pages, setPages] = useState({});
  useEffect(() => { setPages({}); }, [q]);
  const pq = Object.entries(pages).map(([k, v]) => `&page.${k}=${v}`).join('');
  const [res] = useLoad(() => api.get(`/admin/reports/${kind}?${q}${pq}`), [q, pq]);
  const r = res.data;
  const onSort = (k) => set(k === st.sort ? { dir: st.dir === 'desc' ? 'asc' : 'desc' } : { sort: k, dir: TEXT_SORT[k] ? 'asc' : 'desc' });
  const ss = SERVER_SORT[kind] && { map: SERVER_SORT[kind], sort: st.sort, dir: st.dir, onSort };
  const fl = r && r.filters ? Object.entries(r.filters) : [];
  // Catatan cara hitung -> tooltip di judul; yang memuat angka nyata, peringatan, dan koreksi harga beli tetap tampil.
  const keep = (n) => /Rp\d|^\d|Ditampilkan|^Hanya informasi|^Angka bisa berubah|saldo awal|^Perhatian/.test(n);
  const keepNotes = r ? (r.notes || []).filter(keep) : [];
  const tipNotes = r ? (r.notes || []).filter((n) => !keep(n)) : [];
  if (SNAPSHOT[kind]) { const i = tipNotes.findIndex((n) => /^Posisi saat ini/.test(n)); if (i >= 0) tipNotes.splice(i, 1); } // sudah tampil di lencana
  if (kind === 'product-sales') tipNotes.push('Untuk melihat barang terlaris, urutkan kolom Terjual dari terbesar.');
  const noteTip = tipNotes.join(' ');
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} tip=${noteTip} title=${STMT_TITLE[kind] || (kind === 'product-sales' || headTitle ? '' : 'Laporan ') + title}><${DownloadButtons} kind=${kind} query=${q} rows=${r && r.tables && r.tables[0] ? (r.tables[0].total_rows || (r.tables[0].rows || []).length) : 0} /><//>
    ${head}
    ${SNAPSHOT[kind] ? html`<div class="mb-4 flex items-center gap-2" id="pn"><${Badge} kind="ok">PER HARI INI<//><span class="text-sm text-ink-3">Posisi saat ini, tanpa pilihan periode.</span></div>`
      : html`<${PeriodNav} value=${st} onChange=${setSt} range />`}
    ${FILTER_KINDS[kind] && html`<${Filters} kind=${kind} st=${st} set=${set} />`}
    <div id="rep" class=${res.busy ? 'opacity-60 transition-opacity duration-fast' : 'transition-opacity duration-fast'}>
      ${res.err && html`<div class="msg msg-err">${res.err}${/saldo awal/i.test(res.err) && can('finance.manage') ? html` <a class="font-semibold underline" href="#/books">Buka Keuangan › Saldo awal</a>` : ''}</div>`}
      ${!r && !res.err && html`<div class="text-ink-3">Memuat…</div>`}
      ${r && html`<div class="mb-2 text-sm text-ink-3">${r.period || ''} · dibuat ${dateTime(r.generated)}${fl.length > 0 && ' · ' + fl.map(([k, v]) => k + ': ' + v).join('; ')}</div>
        ${keepNotes.filter((n) => TOP_NOTE.test(n)).map((n) => html`<div class="msg msg-warn mb-4" data-note>${n}</div>`)}
        ${(r.cards || []).length > 0 && html`<div class="mb-4 grid gap-4 sm:grid-cols-2 xl:grid-cols-4">${r.cards.map((c) => TA ? html`<${StatCard} c=${c} />` : html`<div class="card p-4">
          <div class="text-sm font-semibold text-ink-3">${c.label}</div>
          <div class="mt-1 text-[26px] font-bold leading-tight tabular-nums">${fmt(c.value, c.kind === 'text' ? 'text' : c.kind)}</div>
          ${c.note && html`<div class="mt-1 text-xs text-ink-3">${c.note}</div>`}</div>`)}</div>`}
        ${(r.charts || []).map((c) => html`<div class="mb-4"><${BarChart} c=${c} /></div>`)}
        <div class="grid gap-4">${(r.tables || []).map((t, i) => t.style === 'statement' ? html`<${StatementTable} t=${t} title=${STMT_TITLE[kind] || title} period=${r.period} key=${i} />` : html`<${ReportTable} t=${t} ss=${i === 0 ? ss : null} onPage=${(k, n) => setPages((p) => ({ ...p, [k]: n }))} key=${i + (t.title || '')} />`)}</div>
        ${keepNotes.filter((n) => !TOP_NOTE.test(n)).map((n) => html`<div class="mt-2 text-sm text-ink-3">${n}</div>`)}`}
    </div></div>`;
}

export function ReportPage({ args }) {
  const kind = args[0] || REPORTS[0][0];
  if (kind === 'analysis') {
    const sub = ANALYSIS.some((a) => a[0] === args[1]) ? args[1] : 'cashier';
    const head = html`<div class="mb-4" id="an"><${Segmented} items=${ANALYSIS} value=${sub} onChange=${(v) => { location.hash = '#/reports/analysis/' + v; }} /></div>`;
    return html`<${Report} kind=${'sales-by-' + sub} key=${sub} head=${head} headTitle="Analisis penjualan" />`;
  }
  return html`<${Report} kind=${kind} key=${kind} />`;
}
