// Aplikasi kasir POS Mekar (Preact + htm + Tailwind, tema Hangat).
// Desain: docs/03-design/02-layar-kasir.md · Perilaku: docs/02-system/10-frontend.md §4.
import { html, render } from '../shared/html.js';
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { Dialog, Button, Icon, Badge, MoneyInput, NumberRoll, Brand, BrandLogo, brandTitle } from '../shared/ui/index.js';
import { setRootHandler, lastWasScan } from '../shared/ui/keys.js';
import { installIcons } from '../shared/icons.js';
import { num, rupiah, dayLong, unitLabel, parseMoney } from '../shared/format.js';
import { beep, setSound } from '../shared/sound.js';
import {
  S, api, emit, useStore, can, openDialog, closeAll, focusScan, showLast, loadCart, clearCart, stationCode, saveStationCode,
  changed, reprice, addUnit, addBundle, deleteSelected, addHintQty, setQtyFirst, checkPrinter, pricedLine, pricedFresh,
  openQtyText, vatText,
} from './store.js';
import { SearchDialog, EditDialog, OpenPriceDialog, MemberDialog, PayDialog } from './dialogs.js';
import { MenuDialog, CloseShiftDialog } from './menu.js';

installIcons();

// ---------------- Start & sesi ----------------
async function start() {
  try { S.info = await api.get('/public/info'); } catch (e) { S.screen = 'error'; S.loginMsg = e.message; emit(); return; }
  document.title = brandTitle(storeName(), 'Kasir');
  if (api.hasToken()) {
    try { await afterLogin(await api.get('/auth/me')); return; } catch (e) { api.setToken(''); }
  }
  S.screen = 'login'; emit();
}

export async function afterLogin(me) {
  S.user = me.user;
  if (me.shift_elsewhere) {
    api.setToken('');
    S.loginMsg = `Anda masih punya shift terbuka di ${me.shift_elsewhere}. Tutup dulu di sana.`;
    S.screen = 'login'; emit();
    return;
  }
  S.station = await api.get('/kasir/station');
  setSound(S.station.sound);
  const cur = await api.get('/kasir/shift/current');
  S.shift = cur.shift;
  loadCart();
  S.screen = S.shift ? 'pos' : 'shift';
  emit();
  if (S.shift) {
    reprice();
    if (S.shift.status === 'closing') openDialog(CloseShiftDialog, { summary: cur.summary });
  }
}

export async function logout() {
  try { await api.post('/auth/logout'); } catch (e) { /* abaikan */ }
  api.setToken('');
  S.lines = []; S.member = null; S.priced = null; S.user = null; S.dialogs = []; S.done = null;
  S.loginMsg = '';
  S.screen = 'login'; emit();
}

api.on('unauthorized', () => { if (S.user && S.screen === 'pos') openDialog(ReloginDialog); });

// ---------------- Layar masuk & buka shift ----------------
function storeName() { return (S.info && S.info.store && S.info.store.name) || ''; }

// brand: tampilkan nama toko + "powered by POS Mekar" sebagai judul kartu.
function CenterCard({ title, sub, children, onSubmit, brand }) {
  return html`<main class="grid min-h-full place-items-center bg-canvas p-6">
    <form class="grid w-full max-w-[420px] gap-4 rounded-lg border border-line bg-paper p-8 shadow-2 motion-safe:animate-page-in" autocomplete="off" onSubmit=${(e) => { e.preventDefault(); onSubmit(e); }}>
      ${brand ? html`<h1 class="m-0"><${Brand} name=${storeName()} size="lg" subCls="text-ink-2" /></h1>`
    : html`<h1 class="flex items-center gap-3 text-xl font-bold"><${BrandLogo} size=${48} />${title}</h1>`}
      ${sub && html`<p class="-mt-2 text-ink-2">${sub}</p>`}
      ${children}
    </form></main>`;
}

function Login() {
  const st = S.info.stations || [];
  const [station, setStation] = useState(stationCode() || (st[0] && st[0].code) || '');
  const [err, setErr] = useState(S.loginMsg);
  const [warn, setWarn] = useState(false); // kotak kuning: shift/meja bukan kesalahan sandi (SA 13 B.3)
  const [busy, setBusy] = useState(false);
  const u = useRef(); const p = useRef();
  useLayoutEffect(() => { u.current.focus(); }, []);
  const submit = async () => {
    setBusy(true);
    try {
      const r = await api.post('/auth/login', { username: u.current.value.trim(), password: p.current.value, app: 'kasir', station_code: station });
      saveStationCode(station);
      api.setToken(r.token);
      S.loginMsg = '';
      await afterLogin(r.session);
    } catch (e) { setErr(e.message || 'Terjadi kesalahan: tidak ada pesan dari server'); setWarn(e.code === 'shift_elsewhere' || e.code === 'station_busy'); setBusy(false); p.current.select(); }
  };
  return html`<${CenterCard} brand sub="Masuk untuk mulai melayani pembeli" onSubmit=${submit}>
    <label class="field"><span>Meja kasir</span><select name="station" class="input" value=${station} onChange=${(e) => setStation(e.target.value)}>
      ${st.map((s) => html`<option value=${s.code}>${s.name}</option>`)}</select></label>
    <label class="field"><span>Nama pengguna</span><input ref=${u} name="username" class="input" autocapitalize="off" spellcheck="false" /></label>
    <label class="field"><span>Kata sandi</span><input ref=${p} name="password" type="password" class="input" /></label>
    ${err && html`<div id="lerr" class=${'msg motion-safe:animate-shake ' + (warn ? 'msg-warn' : 'msg-err')}>${err}</div>`}
    <button type="submit" class="btn btn-primary btn-lg w-full" disabled=${busy}>MASUK <kbd>Enter</kbd></button>
  <//>`;
}

function OpenShift() {
  const [v, setV] = useState(null);
  const [err, setErr] = useState('');
  const ref = useRef();
  useLayoutEffect(() => { ref.current.focus(); }, []);
  const first = (S.user.full_name || '').split(' ')[0];
  const submit = async () => {
    try {
      const r = await api.post('/kasir/shift/open', { opening_cash: v || 0 });
      S.shift = r.shift; S.screen = 'pos'; emit(); reprice();
    } catch (e) { setErr(e.message); }
  };
  return html`<${CenterCard} title="Buka Shift" sub=${`Halo, ${first} · ${S.user.station_name} · ${dayLong()}`} onSubmit=${submit}>
    <label class="field"><span>Uang modal di laci</span><${MoneyInput} inputRef=${ref} name="cash" size="lg" value=${v} onValue=${setV} /></label>
    ${err && html`<div class="msg msg-err">${err}</div>`}
    <button type="submit" class="btn btn-primary btn-lg w-full">BUKA SHIFT <kbd>Enter</kbd></button>
    <button type="button" class="btn btn-ghost" onClick=${logout}>Keluar</button>
  <//>`;
}

function ReloginDialog() {
  const p = useRef();
  const [err, setErr] = useState('');
  const go = async () => {
    try {
      const r = await api.post('/auth/login', { username: S.user.username, password: p.current.value, app: 'kasir', station_code: S.user.station_code });
      api.setToken(r.token);
      closeAll();
      await afterLogin(r.session);
    } catch (e) { setErr(e.message); }
  };
  return html`<${Dialog} title="Masuk lagi" noClose actions=${html`<${Button} onClick=${logout}>Keluar<//><${Button} variant="primary" data-primary onClick=${go}>MASUK <kbd>Enter</kbd><//>`}>
    <div class="msg msg-warn">Sesi berakhir. Ketik kata sandi untuk melanjutkan. Keranjang tidak hilang.</div>
    <label class="field"><span>Kata sandi untuk ${S.user.username}</span><input ref=${p} name="p" type="password" class="input" /></label>
    ${err && html`<div class="msg msg-err">${err}</div>`}<//>`;
}
// ---------------- Layar transaksi ----------------
function Pill({ state, children, title }) {
  const dot = state === 'ok' ? 'bg-success' : state === 'fail' ? 'bg-danger' : 'bg-line-strong';
  return html`<span class=${'inline-flex min-h-ctl-sm items-center gap-2 rounded-pill px-3 text-sm ' + (state === 'fail' ? 'bg-danger/25 text-white' : 'bg-white/10 text-bar-ink/80')} title=${title}>
    <span class=${'h-2 w-2 rounded-full ' + dot}></span>${children}</span>`;
}

function TopBar() {
  const initial = (S.user.full_name || '?').charAt(0).toUpperCase();
  const prn = S.printer;
  return html`<header class="flex h-[52px] flex-none items-center gap-4 bg-bar px-4 text-bar-ink">
    <${Brand} name=${storeName()} size="sm" subCls="text-bar-ink/60" class="max-w-[280px]" />
    <span class="flex items-center gap-2 text-sm text-bar-ink/80"><span class="grid h-7 w-7 place-items-center rounded-full bg-white/15 text-sm font-bold text-bar-ink">${initial}</span>
      <b class="text-bar-ink">${S.user.full_name}</b> · ${S.user.station_name}</span>
    <span class="flex-1"></span>
    <span id="srv"><${Pill} state=${S.online ? 'ok' : 'fail'}>${S.online ? 'Server' : 'Server putus'}<//></span>
    <span id="prn" class=${prn === 'fail' ? 'off' : prn === 'idle' ? 'idle' : ''} title=${S.printerWhy}><${Pill} state=${prn} title=${S.printerWhy}>${prn === 'ok' ? 'Printer siap' : prn === 'fail' ? 'Cetak gagal' : 'Printer belum siap'}<//></span>
    <button type="button" id="bmenu" class="btn btn-sm border-white/25 bg-white/5 text-bar-ink shadow-none hover:bg-white/10" onClick=${openMenu}><${Icon} name="i-menu" />Lainnya <kbd>F10</kbd></button>
  </header>`;
}

function ScanRow() {
  const ref = useRef();
  useLayoutEffect(() => { if (!S.dialogs.length) ref.current.focus(); }, []);
  const onKey = (e) => {
    const input = e.target;
    if (e.key === '+' && !input.value.trim() && S.sel >= 0) {
      e.preventDefault();
      if (!addHintQty(S.sel)) beep('error');
      return;
    }
    if ((e.key === '*' || e.key === 'x' || e.key === 'X') && /^\d{1,5}$/.test(input.value.trim())) {
      e.preventDefault();
      const n = parseInt(input.value.trim(), 10);
      input.value = '';
      if (n > 0) setQtyFirst(n);
      return;
    }
    if (e.key === 'Enter') {
      e.preventDefault();
      const code = input.value.trim();
      input.value = '';
      if (code) scanCode(code);
    }
  };
  return html`<div class="flex gap-2">
    ${S.qtyFirst > 0 && html`<span class="inline-flex flex-none items-center rounded bg-primary px-4 text-lg font-bold text-white motion-safe:animate-pop-in">JUMLAH ${num(S.qtyFirst)} ×</span>`}
    <div class="relative flex-1">
      <span class="pointer-events-none absolute left-4 top-0 flex h-ctl-lg items-center text-ink-3"><${Icon} name="i-barcode" size=${22} /></span>
      <input ref=${ref} id="scan" class="h-ctl-lg w-full rounded-lg border-2 border-bar bg-paper pl-12 pr-4 text-lg placeholder:text-ink-3 focus:border-primary" placeholder="Scan barcode di sini" autocomplete="off" spellcheck="false" onKeyDown=${onKey} disabled=${S.shift && S.shift.status === 'closing'} />
    </div></div>`;
}

function LastMsg() {
  const m = S.last;
  if (!m) return html`<div id="last" class="min-h-ctl-sm"></div>`;
  const cls = m.kind === 'ok' ? 'msg-ok' : m.kind === 'err' ? 'msg-err motion-safe:animate-shake' : m.kind === 'warn' ? 'msg-warn' : 'msg-info';
  return html`<div id="last" class="min-h-ctl-sm"><div key=${m.seq} class=${'msg flex min-h-ctl-sm items-center gap-2 py-1 motion-safe:animate-fade-in ' + cls}>
    <${Icon} name=${m.kind === 'ok' ? 'i-check' : m.kind === 'err' ? 'i-x' : 'i-alert'} />
    <span class="flex-1">${m.text}${m.price != null ? html` · <b>${rupiah(m.price)}</b>` : ''}</span>
    ${m.action && html`<${Button} size="sm" icon=${m.action.label === 'Urungkan' ? 'i-undo' : 'i-print'} onClick=${(e) => { e.stopPropagation(); m.action.fn(); }}>${m.action.label}<//>`}
  </div></div>`;
}

function lineView(i) {
  const l = S.lines[i];
  const p = pricedLine(i);
  if (!p) return { qty: l.qty, price: l.open ? l.price : l.price != null ? l.price : null, sub: l.open ? l.open_total || null : l.price != null ? l.price * l.qty : null, badges: [], normal: null, free: 0 };
  const promoNoBundle = p.promo_discount - (p.bundle_discount || 0);
  const sub = p.gross - promoNoBundle;
  // Harga per barang = harga rak; potongan promo tampil sebagai "harga normal" / baris paket (ulasan UX #5).
  const bundleOnly = p.bundle_discount && p.bundle_discount === p.promo_discount;
  const price = p.open_price || bundleOnly ? p.unit_price : Math.round(sub / p.qty);
  return { qty: p.qty, price, sub: bundleOnly ? p.gross : sub, badges: p.badges || [], normal: price !== p.unit_price && !p.open_price ? p.unit_price : null, free: p.free_qty, p };
}

function Cart() {
  const tb = useRef();
  useEffect(() => {
    const sel = tb.current && tb.current.querySelector('tr.sel');
    if (sel) sel.scrollIntoView({ block: 'nearest' });
  });
  useEffect(() => {
    if (!S.flashKey) return undefined;
    const t = setTimeout(() => { S.flashKey = 0; emit(); }, 900);
    return () => clearTimeout(t);
  }, [S.flashKey]);
  const rows = [];
  S.lines.forEach((l, i) => {
    const v = lineView(i);
    const kind = (v.p && v.p.kind) || l.kind;
    const badges = v.badges.filter((b) => b !== 'HARGA DIISI');
    const sel = i === S.sel;
    const qtyTxt = l.open ? (v.p ? openQtyText(v.p.qty, v.p.price_per || 1, l.unit_name) : '…') : num(v.qty);
    rows.push(html`<tr key=${l.key} data-i=${i} onClick=${() => { S.sel = i; emit(); focusScan(); }}
      class=${'cursor-pointer border-b border-line transition-colors duration-fast ' + (sel ? 'sel bg-select' : 'hover:bg-canvas/60') + (l.key === S.flashKey ? ' new motion-safe:animate-row-in flash' : '')}>
      <td class="h-12 w-11 px-3 text-center text-ink-3">${i + 1}</td>
      <td class="name px-3 py-2"><span class="font-semibold">${l.name}</span>${v.p && v.p.vat_rate_bp > 0 ? html`<span class="vstar ml-1 text-primary" title="kena PPN">*</span>` : ''}
        ${l.factor > 1 && !l.open ? html` <span class="ml-1 rounded-sm bg-primary-soft px-2 text-sm font-semibold text-primary-ink">${unitLabel(l.unit_name, l.factor)}</span>` : ''}
        ${badges.map((b) => html` <${Badge} kind="promo">${b}<//>`)}
        ${l.open && html` <${Badge} kind="warn">HARGA DIISI<//>`}
        ${kind === 'recipe' && html` <${Badge}>RACIKAN<//>`}${kind === 'coin' && html` <${Badge}>KOIN<//>`}
        ${v.normal != null && html`<small class="block text-sm text-ink-3">harga normal <s>${num(v.normal)}</s></small>`}</td>
      <td class="num px-3 text-right"><span key=${l.key === S.pulseKey ? 'p' + S.pulseSeq : 'q'} class="q inline-block min-w-[40px] rounded-sm bg-canvas px-2 py-1 text-center font-bold motion-safe:animate-pulse1">${qtyTxt}</span></td>
      <td class="num px-3 text-right">${v.price == null ? '…' : num(v.price)}</td>
      <td class="num sub px-3 text-right font-bold">${v.sub == null ? '…' : num(v.sub)}</td></tr>`);
    if (v.free) rows.push(html`<tr key=${l.key + 'f'} class="free border-b border-line text-success-ink"><td></td><td class="name h-9 px-3">↳ ${l.name} · gratis <span class="text-sm font-normal text-ink-3">(bonus promo${(v.badges || []).find((b) => /GRATIS/i.test(b)) ? ' ' + (v.badges || []).find((b) => /GRATIS/i.test(b)) : ''}, tidak dihitung bayar)</span></td><td class="num px-3 text-right">${num(v.free)}</td><td class="num px-3 text-right">0</td><td class="num px-3 text-right">0</td></tr>`);
    const h = v.p && v.p.promo_hint;
    if (h) {
      rows.push(html`<tr key=${l.key + 'h'} class="phint border-b border-line bg-primary-soft/50"><td></td><td colspan="4" class="px-3 py-2">
        <div class="flex items-center gap-3"><span class="flex flex-1 items-center gap-2 text-primary-ink"><${Icon} name="i-tag" />${hintText(h, l)}</span>
        <button type="button" class="btn btn-sm" data-add=${i} onClick=${(e) => { e.stopPropagation(); addHintQty(i); }}>+${num(h.add_qty)} ${l.name}${sel ? html` <kbd>+</kbd>` : ''}</button></div></td></tr>`);
    }
  });
  if (S.priced) {
    for (const b of S.priced.bundles || []) rows.push(html`<tr class="bundle border-b border-line text-primary-ink"><td></td><td class="name h-9 px-3 font-semibold">PAKET ${b.name} ×${num(b.sets)}</td><td></td><td></td><td class="num px-3 text-right font-bold">−${num(b.discount)}</td></tr>`);
    if (S.priced.vat_amount > 0 && S.lines.length) rows.push(html`<tr class="vnote"><td></td><td colspan="4" class="px-3 py-2 text-sm text-ink-3">* kena ${S.priced.vat_label || 'PPN'}</td></tr>`);
  }
  return html`<div id="cartbox" class="relative min-h-0 flex-1 overflow-auto rounded-card border border-line bg-paper shadow-1">
    <table class="w-full border-collapse">
      <thead class="sticky top-0 z-[1] bg-canvas text-sm text-ink-3"><tr><th class="px-3 py-2 text-center font-semibold">No</th><th class="px-3 py-2 text-left font-semibold">Barang</th>
        <th class="px-3 py-2 text-right font-semibold">Jml</th><th class="px-3 py-2 text-right font-semibold">Harga</th><th class="px-3 py-2 text-right font-semibold">Subtotal</th></tr></thead>
      <tbody id="cart" ref=${tb}>${rows}</tbody></table>
    ${!S.lines.length && html`<div class="empty absolute inset-0 top-10 grid place-content-center justify-items-center gap-2 text-lg text-ink-3"><${Icon} name="i-cart" size=${56} />Scan barang untuk memulai</div>`}
  </div>`;
}

// Saran promo: teks dan tombol satu makna (ulasan UX #6).
function hintText(h, l) {
  if (h.free) return `Tambah ${num(h.add_qty)} lagi, gratis (promo ${l.name})`;
  return h.text;
}

function Side() {
  const p = S.priced;
  const fresh = pricedFresh();
  const count = p && fresh ? p.item_count : S.lines.reduce((a, l) => a + (l.open ? 1 : l.qty), 0);
  let reason = '';
  if (!S.online) reason = 'Bayar belum bisa: server tidak terhubung.';
  else if (S.lines.length && S.priceError) reason = 'Bayar belum bisa: ' + S.priceError;
  const canPay = S.lines.length && !reason && fresh;
  const h = p && p.member_hint;
  return html`<aside class="flex w-90 flex-none flex-col gap-3 border-l border-line bg-paper p-4">
    ${S.member ? html`<div id="mbox" class="rounded-card border border-info/30 bg-info-soft p-3">
        <div class="flex items-center justify-between gap-2"><span><${Badge} kind="muted">MEMBER<//> <b>${S.member.name}</b></span>
          <${Button} size="sm" variant="ghost" onClick=${() => { S.member = null; changed(); focusScan(); }}>Lepas<//></div>
        ${h && (h.need_more > 0 || h.current) && html`<div class="mt-1 text-sm text-info">${h.need_more > 0 ? `Belanja ${rupiah(h.need_more)} lagi untuk ${h.next_benefit}` : `Dapat ${h.current}`}</div>`}</div>`
      : html`<div id="mbox" class="flex items-center gap-3 rounded-card border-2 border-dashed border-line-2 p-3 text-ink-3"><${Icon} name="i-user" /><span class="flex-1">Belum ada member</span>
        <${Button} size="sm" onClick=${() => openDialog(MemberDialog)}>Member <kbd>F8</kbd><//></div>`}
    <div id="sums" class="grid gap-1 px-1">
      <div class="flex justify-between"><span class="text-ink-2">Jumlah barang</span><b>${num(count)}</b></div>
      ${p && html`<div class="flex justify-between"><span class="text-ink-2">Subtotal</span><span>${rupiah(p.gross_total)}</span></div>`}
      ${p && p.promo_discount - (p.member_price_saving || 0) > 0 && html`<div class="flex justify-between font-semibold text-primary"><span>Hemat promo</span><span>−${rupiah(p.promo_discount - (p.member_price_saving || 0))}</span></div>`}
      ${p && p.member_price_saving > 0 && html`<div class="flex justify-between font-semibold text-primary"><span>Harga member</span><span>−${rupiah(p.member_price_saving)}</span></div>`}
      ${p && p.member_discount > 0 && html`<div class="flex justify-between font-semibold text-info"><span>Diskon member</span><span>−${rupiah(p.member_discount)}</span></div>`}
      ${p && p.vat_amount > 0 && html`<div class="flex justify-between"><span class="text-ink-2">${vatText(p)}</span><span>${rupiah(p.vat_amount)}</span></div>`}
    </div>
    <div class="rounded-card px-4 py-3 text-bar-ink shadow-2" style="background:linear-gradient(135deg,rgb(var(--bar)),rgb(90 62 42))">
      <div class="text-sm font-bold tracking-[.14em] text-bar-ink/60">TOTAL</div>
      <div id="total" class="text-right text-total font-extrabold"><small class="mr-2 text-[.42em] font-semibold text-bar-ink/60">Rp</small><${NumberRoll} value=${p ? p.total : 0} format=${num} /></div>
    </div>
    <div class="flex-1"></div>
    <div class="grid grid-cols-2 gap-2">
      <button type="button" id="bsearch" class="btn min-h-[76px] flex-col gap-[6px] rounded-[18px] px-4 py-3 text-sm" onClick=${() => openDialog(SearchDialog)}><${Icon} name="i-search" size=${20} />Cari barang <kbd>F2</kbd></button>
      <button type="button" id="bedit" class="btn min-h-[76px] flex-col gap-[6px] rounded-[18px] px-4 py-3 text-sm" onClick=${openEdit}><${Icon} name="i-edit" size=${20} />Jumlah / satuan <kbd>F4</kbd></button>
      <button type="button" id="bdel" class="btn btn-danger col-span-2 rounded-[18px]" onClick=${deleteSelected}><${Icon} name="i-trash" />Hapus barang <kbd>Del</kbd></button>
    </div>
    <button type="button" id="paybtn" class="btn btn-primary min-h-pay rounded-[18px] text-lg font-bold" disabled=${!canPay} onClick=${openPay}><${Icon} name="i-wallet" size=${22} />BAYAR <kbd>F9</kbd></button>
    ${reason && html`<div id="payreason" class="text-sm font-semibold text-danger">${reason}</div>`}
  </aside>`;
}

function Pos() {
  return html`<section id="pos" class="flex h-full flex-col">
    <${TopBar} />
    ${!S.online && html`<div class="offline flex flex-none items-center gap-2 bg-danger px-4 py-2 font-semibold text-white"><${Icon} name="i-wifi-off" />Tidak terhubung ke server. Transaksi belum bisa dibayar. Cek kabel jaringan atau panggil Supervisi.</div>`}
    <div class="flex min-h-0 flex-1">
      <div class="flex min-w-0 flex-1 flex-col gap-2 p-4">
        <${ScanRow} /><${LastMsg} /><${Cart} />
      </div>
      <${Side} />
    </div>
  </section>`;
}

// ---------------- Transaksi selesai ----------------
function Done() {
  const d = S.done;
  const big = useRef();
  useLayoutEffect(() => {
    const b = big.current;
    if (b) { let fs = parseFloat(getComputedStyle(b).fontSize); while (b.scrollWidth > b.clientWidth && fs > 32) { fs -= 4; b.style.fontSize = fs + 'px'; } }
    let armed = false;
    const t = setTimeout(() => { armed = true; }, 300);
    // Tombol apa pun menutup layar ini dan tetap dijalankan (scan barang berikutnya, F10, dst).
    // Dipasang di window (capture) supaya berjalan sebelum pengendali keyboard utama.
    const close = (e) => {
      if (['Shift', 'Control', 'Alt'].indexOf(e.key) >= 0) return;
      const scan = document.getElementById('scan');
      const scanned = e.key === 'Enter' && scan && scan.value.trim(); // scanner sudah mengetik barang berikutnya
      if (!armed && !scanned) { if (e.key === 'Enter') e.preventDefault(); return; }
      S.done = null; emit();
      if (!scanned && (e.key === 'Escape' || e.key === 'Enter')) { e.preventDefault(); e.stopPropagation(); }
      if (scan) scan.focus();
    };
    window.addEventListener('keydown', close, true);
    return () => { clearTimeout(t); window.removeEventListener('keydown', close, true); };
  }, []);
  const s = d.sale;
  return html`<div id="done" class="overlay fixed inset-0 z-40 grid place-items-center bg-bar/55 motion-safe:animate-fade-in" onClick=${() => { S.done = null; emit(); focusScan(); }}>
    <div class="grid w-[640px] max-w-[94vw] justify-items-center gap-3 rounded-lg bg-paper p-8 text-center shadow-3 motion-safe:animate-dlg-in">
      <span class="grid h-16 w-16 place-items-center rounded-full bg-success-soft text-success motion-safe:animate-pop-in"><${Icon} name="i-check" size=${36} /></span>
      <b class="text-lg">Transaksi selesai${d.printed ? ' · Struk dicetak' : ''}</b>
      ${d.method === 'cash' ? html`<div class="text-sm font-bold tracking-[.14em] text-ink-3">KEMBALIAN</div>
          <div ref=${big} class="bigchange w-full overflow-hidden whitespace-nowrap text-center text-display font-bold text-success-ink motion-safe:animate-pop-in">${rupiah(s.change_amount || 0)}</div>`
        : html`<div class="text-xl font-bold">${rupiah(s.total)} · ${{ qris: 'QRIS', transfer: 'Transfer', debt: 'Utang' }[d.method] || ''}</div>`}
      ${d.method === 'debt' && html`<div class="msg msg-warn">Lembar pertama untuk pembeli, lembar kedua simpan di toko.</div>`}
      ${d.priceChanged && html`<div class="msg msg-warn">Harga sempat berubah saat transaksi; total di struk sudah memakai harga terbaru.</div>`}
      ${!d.printed && html`<div class="msg msg-warn">Struk gagal dicetak. Pakai tombol Cetak ulang di bawah kolom scan.</div>`}
      <div class="text-sm text-ink-2">Scan barang berikutnya untuk transaksi baru</div>
    </div></div>`;
}

// ---------------- Aksi ----------------
async function scanCode(code) {
  if (S.shift && S.shift.status === 'closing') return;
  try {
    const r = await api.get('/kasir/lookup/' + encodeURIComponent(code));
    const qty = S.qtyFirst || 1;
    S.qtyFirst = 0;
    if (r.type === 'bundle') addBundle(r.bundle, qty);
    else addUnit(r.unit, qty, openOpenPrice);
  } catch (err) {
    beep('error');
    showLast('err', err.status === 404 ? `Barang tidak ditemukan: ${code}. Cari dengan nama (F2) atau panggil Supervisi.` : err.message);
  }
}
export function openOpenPrice(u, qty, editIndex) { openDialog(OpenPriceDialog, { u, qty, editIndex }); }
function openEdit() {
  if (S.sel < 0 || !S.lines[S.sel]) { showLast('warn', 'Pilih barang di keranjang dulu (↑ ↓).', null, 4000); return; }
  const l = S.lines[S.sel];
  if (l.open) openOpenPrice({ unit_id: l.unit_id, name: l.name, unit_name: l.unit_name, factor: l.factor, price: l.price || 0 }, 0, S.sel);
  else openDialog(EditDialog, { index: S.sel });
}
function openPay() {
  if (!S.lines.length || !pricedFresh() || !S.online) return;
  openDialog(PayDialog);
}
function openMenu() { openDialog(MenuDialog); }

// Pengendali keyboard layar utama (dipanggil keys.js bila tidak ada dialog).
setRootHandler((e) => {
  if (S.screen !== 'pos' || S.done) return;
  const k = e.key;
  if (k === 'F5' || (e.ctrlKey && (k === 'r' || k === 'R'))) { e.preventDefault(); return; }
  const map = { F2: () => openDialog(SearchDialog), F4: openEdit, F8: () => openDialog(MemberDialog), F9: openPay, F10: openMenu };
  if (map[k]) { e.preventDefault(); map[k](); return; }
  if (k === 'Delete') { e.preventDefault(); deleteSelected(); return; }
  if (k === 'ArrowUp' || k === 'ArrowDown') {
    e.preventDefault();
    if (!S.lines.length) return;
    S.sel = Math.max(0, Math.min(S.lines.length - 1, (S.sel < 0 ? S.lines.length - 1 : S.sel) + (k === 'ArrowUp' ? -1 : 1)));
    emit();
    return;
  }
  if (k === 'Escape') { setQtyFirst(0); return; }
  const scan = document.getElementById('scan');
  if (scan && document.activeElement !== scan && k.length === 1 && !e.ctrlKey && !e.altKey) scan.focus();
});
document.addEventListener('click', () => setTimeout(() => { if (S.screen === 'pos' && document.activeElement === document.body) focusScan(); }, 0));

// ---------------- Akar ----------------
function DialogHost() {
  return S.dialogs.map((d) => html`<${d.C} key=${d.id} dlgId=${d.id} ...${d.props} />`);
}

function App() {
  useStore();
  useEffect(() => {
    if (S.screen !== 'pos') return undefined;
    const beat = async () => { try { await api.post('/kasir/heartbeat'); } catch (e) { /* status online diatur api */ } emit(); };
    beat(); checkPrinter();
    const t1 = setInterval(beat, 15000); const t2 = setInterval(checkPrinter, 30000);
    return () => { clearInterval(t1); clearInterval(t2); };
  }, [S.screen]);
  let main;
  if (S.screen === 'loading') main = html`<div class="grid h-full place-items-center text-ink-3">Memuat…</div>`;
  else if (S.screen === 'error') main = html`<${CenterCard} brand onSubmit=${() => location.reload()}><div class="msg msg-err">${S.loginMsg}</div><button type="submit" class="btn btn-primary w-full">Coba lagi</button><//>`;
  else if (S.screen === 'login') main = html`<${Login} />`;
  else if (S.screen === 'shift') main = html`<${OpenShift} />`;
  else main = html`<${Pos} />`;
  return html`${main}<${DialogHost} />${S.done && html`<${Done} />`}`;
}

render(html`<${App} />`, document.getElementById('app'));
start();

export { scanCode };
