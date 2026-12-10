// Aplikasi admin POS Mekar: kerangka Preact (10-frontend §5, 03-layar-admin).
import { html, render } from '../shared/html.js';
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { Dialog, Button, Icon, toast, Brand, brandTitle } from '../shared/ui/index.js';
import { installIcons } from '../shared/icons.js';
import { api, S, can } from './lib.js';
import { closeAllDialogs, TA, crumb } from './ui.js';
import { Palette } from './palette.js';
import { HomePage } from './pages/home.js';
import { ShiftsPage, VoidsPage, DebtsPage } from './pages/daily.js';
import { ProductsPage } from './pages/products.js';
import { ReportPage } from './pages/reportview.js';
import { ReceiptsPage } from './pages/receipts.js';
import { PromosPage } from './pages/promos.js';
import { MembersPage } from './pages/members.js';
import { StockOutPage, OpeningsPage } from './pages/stockout.js';
import { SupplierReturnsPage } from './pages/supreturns.js';
import { StockPage } from './pages/stock.js';
import { SuppliersPage } from './pages/suppliers.js';
import { CashPage } from './pages/cash.js';
import { BooksPage } from './pages/books.js';
import { ImportPage } from './pages/import.js';
import { UsersPage, StationsPage, SettingsPage } from './pages/system.js';

installIcons();

// Laporan di menu samping (submenu), v1.2.0: 11 menu dalam 3 kelompok.
// Stok, Barang keluar, dan Buka bahan tetap bisa dibuka lewat tombol "Laporan" di halamannya (REPORT_TITLES).
export const REPORTS = [
  ['sales', 'Ringkasan penjualan', 'Penjualan'], ['transactions', 'Daftar transaksi'], ['product-sales', 'Penjualan per barang'], ['analysis', 'Analisis penjualan'],
  ['profit-loss', 'Laba kotor', 'Keuangan', '!finance.view'], ['income-statement', 'Laba rugi', 'Keuangan', 'finance.view'], ['equity-changes', 'Perubahan ekuitas', null, 'finance.view'],
  ['balance-sheet', 'Neraca', null, 'finance.view'], ['trial-balance', 'Neraca saldo', null, 'finance.view'], ['cash-flow', 'Arus kas', null, 'finance.view'], ['vat', 'PPN'],
  ['receipts', 'Barang datang', 'Gudang & utang'], ['supplier-debts', 'Utang supplier'], ['customer-debts', 'Utang pembeli'], ['stock-idle', 'Stok tidak laku'],
];
// Judul laporan yang tidak ada di menu (dibuka dari halaman lain).
export const REPORT_TITLES = { 'profit-loss': 'Laba', stock: 'Stok', 'stock-out': 'Barang keluar', 'ingredient-openings': 'Buka bahan' };
// Alamat lama -> alamat baru (bookmark/tautan lama tetap jalan).
const REPORT_ALIAS = { 'gross-profit': ['profit-loss'], 'top-products': ['product-sales'], 'sales-by-cashier': ['analysis', 'cashier'], 'sales-by-hour': ['analysis', 'hour'],
  'sales-by-member': ['analysis', 'member'], 'sales-by-payment': ['analysis', 'payment'] };
// Laporan yang boleh dilihat pengguna ini. r[3] = izin ('!izin' = hanya jika TIDAK punya izin itu).
// Admin (finance.view): Laba rugi, Perubahan ekuitas, Neraca, Neraca saldo, Arus kas. Supervisi: Laba kotor saja.
// Judul kelompok ditaruh di item pertama yang terlihat dalam kelompoknya.
export const visibleReports = () => {
  let g = null; let last = null;
  const out = [];
  for (const r of REPORTS) {
    if (r[2]) g = r[2];
    const p = r[3];
    if (p && (p[0] === '!' ? can(p.slice(1)) : !can(p))) continue;
    out.push([r[0], r[1], g !== last ? g : null]);
    last = g;
  }
  return out;
};
export const reportTitle = (k) => (visibleReports().find((r) => r[0] === k) || [k, REPORT_TITLES[k] || k])[1];

// C: komponen halaman (Preact); menerima args = sisa alamat setelah nama menu.
const NAV = [
  { key: 'home', label: 'Beranda', icon: 'i-home', ok: () => true, C: HomePage },
  { key: 'reports', label: 'Laporan', icon: 'i-chart', ok: () => can('report.view'), sub: REPORTS, C: ReportPage },
  { grp: 'Harian' },
  { key: 'shifts', label: 'Shift & Kas', icon: 'i-clock', ok: () => can('shift.view'), C: ShiftsPage },
  { key: 'voids', label: 'Batal & Retur', icon: 'i-undo', ok: () => can('audit.view'), C: VoidsPage },
  { key: 'debts', label: 'Utang pembeli', icon: 'i-note', ok: () => can('debt.view'), C: DebtsPage },
  { key: 'cash', label: 'Kas & Pengeluaran', icon: 'i-bank', ok: () => can('cash.manage'), C: CashPage },
  { grp: 'Barang & harga' },
  { key: 'products', label: 'Barang', icon: 'i-box', ok: () => can('product.view'), C: ProductsPage },
  { key: 'promos', label: 'Promo & paket', icon: 'i-tag', ok: () => can('promo.manage'), C: PromosPage },
  { key: 'members', label: 'Member', icon: 'i-users', ok: () => can('member.manage'), C: MembersPage },
  { grp: 'Gudang' },
  { key: 'receipts', label: 'Barang datang', icon: 'i-in', ok: () => can('stock.receive'), C: ReceiptsPage },
  { key: 'stock-out', label: 'Barang keluar', icon: 'i-out', ok: () => can('stock.out'), C: StockOutPage },
  { key: 'supplier-returns', label: 'Retur ke supplier', icon: 'i-truck', ok: () => can('stock.supplier_return'), C: SupplierReturnsPage },
  { key: 'openings', label: 'Buka bahan', icon: 'i-cup', ok: () => can('ingredient.open'), C: OpeningsPage },
  { key: 'stock', label: 'Stok', icon: 'i-layers', ok: () => can('product.view'), C: StockPage },
  { key: 'suppliers', label: 'Supplier', icon: 'i-wallet', ok: () => can('supplier.view'), C: SuppliersPage },
  { grp: 'Pembukuan' },
  { key: 'books', label: 'Keuangan', icon: 'i-book', ok: () => can('finance.manage'), C: BooksPage },
  { grp: 'Sistem' },
  { key: 'import', label: 'Impor Excel', icon: 'i-file', ok: () => can('import.run'), C: ImportPage },
  { key: 'users', label: 'Pengguna', icon: 'i-user', ok: () => can('user.manage'), C: UsersPage },
  { key: 'stations', label: 'Meja kasir', icon: 'i-monitor', ok: () => can('station.manage'), C: StationsPage },
  { key: 'settings', label: 'Pengaturan', icon: 'i-gear', ok: () => can('settings.manage'), C: SettingsPage },
];

// ---------- state aplikasi ----------
const A = { screen: 'loading', msg: '', online: true, hash: location.hash };
let redraw = () => {};
const set = (patch) => { Object.assign(A, patch); redraw(); };

api.on('unauthorized', () => { if (S.user) logout('Sesi berakhir. Silakan masuk lagi.'); });
api.on('offline', () => set({ online: false }));
api.on('online', () => set({ online: true }));
window.addEventListener('hashchange', () => { closeAllDialogs(); set({ hash: location.hash }); });

async function start() {
  try { S.info = await api.get('/public/info'); } catch (e) { S.info = {}; }
  applyTitle();
  if (api.hasToken()) {
    try { S.user = (await api.get('/auth/me')).user; set({ screen: 'shell' }); return; } catch (e) { api.setToken(''); }
  }
  set({ screen: 'login' });
}

async function logout(msg) {
  if (!msg) { try { await api.post('/auth/logout'); } catch (e) { /* abaikan */ } }
  S.user = null;
  api.setToken('');
  set({ screen: 'login', msg: msg || '' });
}

function storeName() { return (S.info && S.info.store && S.info.store.name) || ''; }

// Judul tab ikut nama toko; dipanggil lagi setelah Pengaturan toko disimpan.
function applyTitle() { document.title = brandTitle(storeName(), 'Admin'); }
window.addEventListener('posmekar:info', () => { applyTitle(); redraw(); });

// ---------- Masuk ----------
function Login() {
  const u = useRef(); const p = useRef();
  const [err, setErr] = useState(A.msg);
  const [busy, setBusy] = useState(false);
  useLayoutEffect(() => { u.current.focus(); }, []);
  const submit = async (e) => {
    e.preventDefault();
    setBusy(true);
    try {
      const r = await api.post('/auth/login', { username: u.current.value.trim(), password: p.current.value, app: 'admin' });
      api.setToken(r.token);
      S.user = r.session.user;
      set({ screen: 'shell', msg: '' });
    } catch (x) { setErr(x.message); setBusy(false); p.current.select(); }
  };
  return html`<main class="grid min-h-full place-items-center bg-canvas p-6">
    <form class="grid w-full max-w-[400px] gap-4 rounded-lg border border-line bg-paper p-8 shadow-2 motion-safe:animate-page-in" autocomplete="off" onSubmit=${submit}>
      <h1 class="m-0"><${Brand} name=${storeName()} size="lg" subCls="text-ink-2" /></h1>
      <p class="-mt-2 text-ink-2">Masuk ke halaman admin toko</p>
      <label class="field"><span>Nama pengguna</span><input ref=${u} name="username" class="input" autocapitalize="off" spellcheck="false" /></label>
      <label class="field"><span>Kata sandi</span><input ref=${p} name="password" type="password" class="input" /></label>
      ${err && html`<div class="msg msg-err" id="lerr">${err}</div>`}
      <button type="submit" class="btn btn-primary w-full" disabled=${busy}>MASUK</button>
    </form></main>`;
}

// ---------- Ganti kata sandi ----------
function PasswordDialog({ onClose }) {
  const o = useRef(); const n = useRef();
  const [err, setErr] = useState('');
  const save = async () => {
    try {
      await api.post('/auth/password', { old: o.current.value, new: n.current.value });
      onClose(); toast('Kata sandi diganti', 'ok');
    } catch (e) { setErr(e.message); }
  };
  return html`<${Dialog} title="Ganti kata sandi" width=${480} onClose=${onClose}
    actions=${html`<${Button} onClick=${onClose}>Batal<//><${Button} variant="primary" data-primary onClick=${save}>Simpan<//>`}>
    <label class="field"><span>Kata sandi lama</span><input ref=${o} name="old" type="password" class="input" /></label>
    <label class="field"><span>Kata sandi baru (minimal 4 huruf)</span><input ref=${n} name="new" type="password" class="input" /></label>
    ${err && html`<div class="msg msg-err">${err}</div>`}<//>`;
}

// ---------- Kerangka ----------
function parseRoute() {
  const parts = (A.hash.replace(/^#\/?/, '') || 'home').split('/');
  let item = NAV.find((n) => n.key === parts[0] && n.ok());
  if (!item) item = NAV[0];
  const args = item.key === parts[0] ? parts.slice(1) : [];
  if (item.key === 'reports' && !args[0]) args[0] = REPORTS[0][0];
  if (item.key === 'reports' && REPORT_ALIAS[args[0]]) {
    args.splice(0, 1, ...REPORT_ALIAS[args[0]]);
    history.replaceState(null, '', '#/reports/' + args.join('/'));
  }
  return { item, args };
}

function NavLink({ href, on, icon, children, sub }) {
  const base = 'flex items-center gap-3 rounded-sm px-3 no-underline transition-colors duration-fast ';
  const look = sub
    ? 'min-h-[32px] text-sm ' + (on ? 'bg-white/10 font-bold text-white' : 'text-bar-ink/75 hover:bg-white/5 hover:text-white')
    : 'min-h-[36px] font-semibold ' + (on ? 'bg-primary text-white' : 'text-bar-ink/80 hover:bg-white/5 hover:text-white');
  return html`<a href=${href} class=${base + look}>${icon && html`<${Icon} name=${icon} size=${18} class=${on ? '' : 'opacity-70'} />`}${children}</a>`;
}

function Sidebar({ route }) {
  const out = [];
  let grp = null;
  for (const n of NAV) {
    if (n.grp) { grp = n.grp; continue; }
    if (!n.ok()) continue;
    if (grp) { out.push(html`<div class="px-3 pb-1 pt-4 text-[11px] font-bold uppercase tracking-[.12em] text-bar-ink/50">${grp}</div>`); grp = null; }
    const on = route.item === n;
    if (n.sub) {
      out.push(html`<${NavLink} href=${'#/' + n.key} on=${on && false} icon=${n.icon}>${n.label}<span class=${'ml-auto text-xs transition-transform duration-fast ' + (on ? 'rotate-180' : '')}>▾</span><//>`);
      if (on) out.push(html`<div class="mb-2 ml-6 grid gap-px border-l border-white/15 pl-3 motion-safe:animate-fade-in">${visibleReports().map(([k, l, g]) => html`${g && html`<div class="px-2 pb-1 pt-3 text-[10px] font-bold uppercase tracking-[.12em] text-bar-ink/40">${g}</div>`}<${NavLink} sub href=${'#/' + n.key + '/' + k} on=${route.args[0] === k}>${l}<//>`)}</div>`);
    } else out.push(html`<${NavLink} href=${'#/' + n.key} on=${on} icon=${n.icon}>${n.label}<//>`);
  }
  return html`<nav class="flex w-[240px] flex-none flex-col gap-px overflow-auto bg-bar px-3 py-4 text-bar-ink">
    <div class="px-2 pb-4"><${Brand} name=${storeName()} subCls="text-bar-ink/60" /></div>
    ${out}</nav>`;
}

// ---------- Kerangka gaya TailAdmin (body[data-ui="ta"]) ----------
function TaSidebar({ route, collapsed }) {
  const out = [];
  let grp = 'Menu';
  const head = (g) => out.push(collapsed ? html`<div class="my-2 border-t border-line"></div>` : html`<div class="mb-2 mt-4 px-3 text-[11px] font-semibold uppercase tracking-[.14em] text-ink-3/80">${g}</div>`);
  head(grp);
  let first = true;
  for (const n of NAV) {
    if (n.grp) { grp = n.grp; first = false; head(grp); continue; }
    if (!n.ok()) continue;
    const on = route.item === n;
    const cls = 'flex min-h-[40px] items-center gap-3 rounded-sm px-3 font-medium no-underline transition-colors duration-fast ' + (on && !n.sub ? 'bg-primary-soft text-primary' : 'text-ink-2');
    out.push(html`<a href=${'#/' + n.key} class=${cls} title=${n.label}><${Icon} name=${n.icon} size=${20} />${!collapsed && n.label}</a>`);
    if (n.sub && on && !collapsed) {
      out.push(html`<div class="mb-1 grid gap-px">${visibleReports().map(([k, l, g]) => html`${g && html`<div class="px-3 pb-1 pt-3 pl-[44px] text-[11px] font-semibold uppercase tracking-[.1em] text-ink-3/70">${g}</div>`}
        <a href=${'#/reports/' + k} class=${'flex min-h-[36px] items-center rounded-sm pl-[44px] pr-3 text-sm no-underline ' + (route.args[0] === k ? 'bg-primary-soft font-semibold text-primary' : 'text-ink-2')}>${l}</a>`)}</div>`);
    }
  }
  void first;
  return html`<nav class=${'ta-side flex flex-none flex-col overflow-auto border-r border-line bg-paper py-6 transition-[width] duration-fast ' + (collapsed ? 'w-[72px] px-2' : 'w-[260px] px-4')}>
    <div class=${'pb-4 ' + (collapsed ? 'grid place-items-center' : 'px-2')}><${Brand} name=${storeName()} collapsed=${collapsed} subCls="text-ink-3" /></div>
    ${out}</nav>`;
}

function TaTopbar({ onPassword, onToggle, openPal }) {
  const u = S.user;
  const [open, setOpen] = useState(false);
  return html`<header class="relative flex h-[68px] flex-none items-center gap-4 border-b border-line bg-paper px-8">
    <button type="button" id="sbtoggle" class="grid h-11 w-11 place-items-center rounded-sm border border-line bg-paper text-[20px] text-ink-2" aria-label="Lipat menu" onClick=${onToggle}>☰</button>
    <div class="relative max-w-[440px] flex-1"><span class="pointer-events-none absolute left-3 top-0 flex h-ctl items-center text-ink-3"><${Icon} name="i-search" size=${20} /></span>
      <input class="input pl-[40px] pr-[60px]" readonly placeholder="Cari barang, member, nomor struk…" onFocus=${(e) => { e.target.blur(); openPal(); }} onClick=${openPal} />
      <kbd class="absolute right-2 top-2">Ctrl K</kbd></div>
    <span class="flex-1"></span>
    <button type="button" class="flex items-center gap-3 border-0 bg-transparent font-semibold" onClick=${() => setOpen(!open)}>
      <span class="grid h-11 w-11 place-items-center rounded-full bg-info-soft font-bold text-info">${(u.full_name || '?').charAt(0).toUpperCase()}</span>
      <span class="text-left leading-tight">${u.full_name}<small class="block text-xs font-normal text-ink-3">${u.role_label}</small></span></button>
    ${open && html`<div class="absolute right-8 top-[60px] z-10 grid w-[200px] gap-1 rounded-lg border border-line bg-paper p-2 shadow-2">
      <${Button} size="sm" id="pw" onClick=${() => { setOpen(false); onPassword(); }}>Ganti kata sandi<//>
      <${Button} size="sm" id="out" onClick=${() => logout()}>Keluar<//></div>`}
  </header>`;
}

function Topbar({ onPassword }) {
  const u = S.user;
  return html`<header class="flex h-14 flex-none items-center gap-3 border-b border-line bg-paper px-6">
    <span class="flex-1"></span>
    <span class="flex items-center gap-3"><span class="grid h-8 w-8 place-items-center rounded-full bg-info-soft font-bold text-info">${(u.full_name || '?').charAt(0).toUpperCase()}</span>
      <span class="leading-tight"><b>${u.full_name}</b><small class="block text-xs text-ink-3">${u.role_label}</small></span></span>
    <${Button} size="sm" id="pw" onClick=${onPassword}>Ganti kata sandi<//>
    <${Button} size="sm" id="out" onClick=${() => logout()}>Keluar<//>
  </header>`;
}

function Shell() {
  const route = parseRoute();
  const [pw, setPw] = useState(false);
  const [collapsed, setCollapsed] = useState(() => { try { const v = localStorage.getItem('posmekar.admin.side'); return v === null ? window.innerWidth < 1280 : v === '1'; } catch (e) { return false; } });
  const palRef = useRef(() => {});
  const palPages = [];
  { let g = ''; for (const n of NAV) { if (n.grp) { g = n.grp; continue; } if (n.ok()) palPages.push({ label: n.label, group: g, href: '#/' + n.key }); } }
  if (can('report.view')) visibleReports().forEach((r) => palPages.push({ label: 'Laporan ' + r[1], group: 'Laporan', href: '#/reports/' + r[0] }));
  const toggle = () => setCollapsed((c) => { try { localStorage.setItem('posmekar.admin.side', c ? '0' : '1'); } catch (e) { /* abaikan */ } return !c; });
  // breadcrumb: grup menu › halaman (› nama laporan)
  { let g = 'Menu'; for (const n of NAV) { if (n.grp) { g = n.grp; continue; } if (n === route.item) break; }
    const cr = [{ label: g, href: '#/home' }, { label: route.item.label, href: '#/' + route.item.key }];
    if (route.item.key === 'reports') { cr[0] = { label: 'Laporan' }; cr.pop(); cr.push({ label: route.args[0] ? reportTitle(route.args[0]) : 'Laporan' }); }
    crumb.v = route.item.key === 'home' ? [] : cr; }
  useEffect(applyTitle, []);
  const { item, args } = route;
  return html`<div class="flex h-full">
    ${TA ? html`<${TaSidebar} route=${route} collapsed=${collapsed} />` : html`<${Sidebar} route=${route} />`}
    <div class="flex min-w-0 flex-1 flex-col">
      ${TA ? html`<${TaTopbar} onPassword=${() => setPw(true)} onToggle=${toggle} openPal=${() => palRef.current()} />` : html`<${Topbar} onPassword=${() => setPw(true)} />`}
      ${!A.online && html`<div class="offline-bar flex-none bg-danger px-6 py-2 font-bold text-white">Tidak terhubung ke server. Periksa jaringan atau komputer server.</div>`}
      <main id="main" class=${'min-h-0 flex-1 overflow-auto px-8 pb-8 ' + (TA ? 'pt-6' : 'pt-6')} style=${TA ? 'scroll-padding-bottom:88px' : null}><${item.C} args=${args} key=${A.hash} /></main>
    </div>
    ${TA && html`<${Palette} pages=${palPages} onOpenRef=${palRef} />`}
    ${pw && html`<${PasswordDialog} onClose=${() => setPw(false)} />`}
  </div>`;
}

function App() {
  const [, tick] = useState(0);
  redraw = () => tick((x) => x + 1);
  if (A.screen === 'loading') return html`<div class="grid h-full place-items-center text-ink-3">Memuat…</div>`;
  if (A.screen === 'login') return html`<${Login} />`;
  return html`<${Shell} />`;
}

render(html`<${App} />`, document.getElementById('app'));
start();
