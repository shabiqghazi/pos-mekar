// Aplikasi kasir POS Mekar (docs/03-design/02-layar-kasir.md, docs/02-system/03-api.md §3).
import { createApi } from '../shared/api.js';
import { rupiah, num, parseMoney, moneyInput, dayLong, unitLabel, esc } from '../shared/format.js';
import { $, el, openDialog, closeDialog, dialogOpen, toast, beep, setSound } from '../shared/ui.js';
import { installIcons, icon } from '../shared/icons.js';
import * as printer from '../shared/printer.js';
import { openMenu, openCloseShift } from './menu.js';

export const api = createApi('kasir');
const app = $('#app');

// ---------------- State ----------------
export const S = {
  info: null,        // /public/info
  user: null,        // sesi
  shift: null,
  station: null,     // /kasir/station: printer_name, paper_mm, sound, store
  lines: [],         // keranjang mentah: {key, unit_id, qty, open_total?, name, unit_name, factor, open}
  priced: null,      // hasil /cart/price
  sel: -1,           // indeks baris terpilih (indeks lines)
  member: null,      // {id, name, phone}
  qtyFirst: 0,
  printerOk: null,
  pendingKeys: null, // ketikan saat dialog sedang dimuat (string) atau null
  lastReceipt: null, // struk terakhir yang gagal dicetak
  clientRef: '',
  priceError: '',
};
let keySeq = 0;

function can(p) { return S.user && S.user.permissions.indexOf(p) >= 0; }
export { can };

function stationCode() {
  try { return localStorage.getItem('posmekar.kasir.station') || ''; } catch (e) { return ''; }
}
function saveStationCode(c) {
  try { localStorage.setItem('posmekar.kasir.station', c); } catch (e) { /* abaikan */ }
}
function cartKey() { return 'posmekar.kasir.cart.' + (S.user ? S.user.user_id : ''); }
function saveCart() {
  try { sessionStorage.setItem(cartKey(), JSON.stringify({ lines: S.lines, member: S.member })); } catch (e) { /* abaikan */ }
}
function loadCart() {
  try {
    const c = JSON.parse(sessionStorage.getItem(cartKey()) || 'null');
    if (c) { S.lines = c.lines || []; S.member = c.member || null; keySeq = S.lines.length + 1; }
  } catch (e) { /* abaikan */ }
}

// ---------------- Start ----------------
installIcons();
api.on('unauthorized', () => { if (S.user) relogin(); });
api.on('offline', () => document.body.classList.add('is-offline'));
api.on('online', () => document.body.classList.remove('is-offline'));

async function start() {
  try {
    S.info = await api.get('/public/info');
  } catch (e) {
    app.innerHTML = `<section class="screen"><div class="center-card"><h1><span class="logo">M</span>POS Mekar</h1><div class="msg err">${esc(e.message)}</div><button class="btn primary block" onclick="location.reload()">Coba lagi</button></div></section>`;
    return;
  }
  if (api.hasToken()) {
    try {
      const me = await api.get('/auth/me');
      await afterLogin(me);
      return;
    } catch (e) { api.setToken(''); }
  }
  showLogin();
}

// ---------------- Masuk ----------------
function showLogin(msg) {
  closeDialog();
  S.user = null;
  const stations = S.info.stations || [];
  const cur = stationCode() || (stations[0] && stations[0].code) || '';
  app.innerHTML = `<section class="screen"><form class="center-card" autocomplete="off">
    <h1><span class="logo">M</span>POS Mekar</h1>
    <p class="sub">Masuk untuk mulai melayani pembeli${S.info.store && S.info.store.name ? ' · ' + esc(S.info.store.name) : ''}</p>
    <label class="field"><span>Meja kasir</span><select name="station">${stations.map((s) => `<option value="${esc(s.code)}" ${s.code === cur ? 'selected' : ''}>${esc(s.name)}</option>`).join('')}</select></label>
    <label class="field"><span>Nama pengguna</span><input name="username" autocapitalize="off" spellcheck="false"></label>
    <label class="field"><span>Kata sandi</span><input name="password" type="password"></label>
    <div class="msg err ${msg ? '' : 'hidden'}" id="lerr">${esc(msg || '')}</div>
    <button class="btn primary block" style="min-height:64px;font-size:var(--fs-lg)">MASUK <kbd>Enter</kbd></button>
  </form></section>`;
  const f = $('form', app);
  f.username.focus();
  f.onsubmit = async (e) => {
    e.preventDefault();
    const btn = $('button', f);
    btn.disabled = true;
    try {
      const r = await api.post('/auth/login', { username: f.username.value.trim(), password: f.password.value, app: 'kasir', station_code: f.station.value });
      saveStationCode(f.station.value);
      api.setToken(r.token);
      await afterLogin(r.session);
    } catch (err) {
      const box = $('#lerr', f);
      box.textContent = err.message;
      box.classList.remove('hidden');
      btn.disabled = false;
      f.password.select();
    }
  };
}

function relogin() {
  // Sesi habis: dialog masuk ulang, keranjang tetap.
  if (dialogOpen() && $('#relogin')) return;
  const d = openDialog({ title: 'Masuk lagi', noClose: true, noEsc: true });
  d.body.innerHTML = `<div class="msg warn" id="relogin">Sesi berakhir. Ketik kata sandi untuk melanjutkan. Keranjang tidak hilang.</div>
    <label class="field"><span>Nama pengguna</span><input name="u" value="${esc(S.user.username)}"></label>
    <label class="field"><span>Kata sandi</span><input name="p" type="password"></label>
    <div class="msg err hidden" id="rerr"></div>
    <div class="actions"><button class="btn" id="rout">Keluar</button><button class="btn primary" data-primary id="rok">MASUK <kbd>Enter</kbd></button></div>`;
  const p = $('[name=p]', d.body);
  p.focus();
  $('#rout', d.body).onclick = () => showLogin();
  $('#rok', d.body).onclick = async () => {
    try {
      const r = await api.post('/auth/login', { username: $('[name=u]', d.body).value.trim(), password: p.value, app: 'kasir', station_code: S.user.station_code });
      api.setToken(r.token);
      closeDialog();
      await afterLogin(r.session);
    } catch (err) {
      const b = $('#rerr', d.body); b.textContent = err.message; b.classList.remove('hidden');
    }
  };
}

async function afterLogin(me) {
  S.user = me.user;
  if (me.shift_elsewhere) {
    showLogin(`Anda masih punya shift terbuka di ${me.shift_elsewhere}. Tutup dulu di sana.`);
    api.setToken('');
    return;
  }
  S.station = await api.get('/kasir/station');
  setSound(S.station.sound);
  const cur = await api.get('/kasir/shift/current');
  S.shift = cur.shift;
  loadCart();
  if (!S.shift) showOpenShift();
  else {
    showPos();
    if (S.shift.status === 'closing') openCloseShift(cur.summary);
  }
}

// ---------------- Buka shift ----------------
function showOpenShift() {
  closeDialog();
  const first = (S.user.full_name || '').split(' ')[0];
  app.innerHTML = `<section class="screen"><form class="center-card" autocomplete="off">
    <h1><span class="logo">M</span>Buka Shift</h1>
    <p class="sub">Halo, ${esc(first)} · ${esc(S.user.station_name)} · ${esc(dayLong())}</p>
    <label class="field"><span>Uang modal di laci</span><input name="cash" class="big-input" placeholder="0"></label>
    <div class="msg err hidden" id="serr"></div>
    <button class="btn primary block" style="min-height:64px;font-size:var(--fs-lg)">BUKA SHIFT <kbd>Enter</kbd></button>
    <button type="button" class="btn ghost" id="sout">Keluar</button>
  </form></section>`;
  const f = $('form', app);
  moneyInput(f.cash);
  f.cash.focus();
  $('#sout', f).onclick = logout;
  f.onsubmit = async (e) => {
    e.preventDefault();
    const v = parseMoney(f.cash.value);
    try {
      const r = await api.post('/kasir/shift/open', { opening_cash: v || 0 });
      S.shift = r.shift;
      showPos();
    } catch (err) {
      const b = $('#serr', f); b.textContent = err.message; b.classList.remove('hidden');
    }
  };
}

export async function logout() {
  try { await api.post('/auth/logout'); } catch (e) { /* abaikan */ }
  api.setToken('');
  S.lines = []; S.member = null; S.priced = null;
  showLogin();
}
export { showLogin };

// ---------------- Layar transaksi ----------------
function showPos() {
  const initial = (S.user.full_name || '?').charAt(0).toUpperCase();
  app.innerHTML = `<section class="app" id="pos">
  <div class="topbar">
    <span class="brand"><span class="logo">M</span>POS Mekar</span>
    <span class="who"><span class="avatar">${esc(initial)}</span><span><b style="color:#fff">${esc(S.user.full_name)}</b> · ${esc(S.user.station_name)}</span></span>
    <span class="grow"></span>
    <span class="pill" id="srv">Server</span><span class="pill" id="prn" title="">Printer</span>
    <button class="btn" id="bmenu">${icon('i-menu')}Lainnya <kbd>F10</kbd></button>
  </div>
  <div class="offline">${icon('i-wifi-off')}Tidak terhubung ke server. Transaksi belum bisa dibayar. Cek kabel jaringan atau panggil Supervisi.</div>
  <div class="main">
    <div class="left">
      <div class="scanrow"><span class="qty-chip" id="qchip"></span><div class="scanwrap">${icon('i-barcode')}<input class="scan" id="scan" placeholder="Scan barcode di sini" autocomplete="off" spellcheck="false"></div></div>
      <div class="last" id="last"></div>
      <div class="cart" id="cartbox">
        <div class="empty">${icon('i-cart')}Scan barang untuk memulai</div>
        <table><thead><tr><th style="text-align:center">No</th><th>Barang</th><th class="num">Jml</th><th class="num">Harga</th><th class="num">Subtotal</th></tr></thead><tbody id="cart"></tbody></table>
      </div>
    </div>
    <div class="right">
      <div class="member-box" id="mbox"></div>
      <div class="sumlist" id="sums"></div>
      <div class="totalbox"><div class="lbl">TOTAL</div><div class="big" id="total"><small>Rp</small>0</div></div>
      <div class="spacer"></div>
      <div class="actgrid">
        <button class="btn" id="bsearch">${icon('i-search')}Cari barang <kbd>F2</kbd></button>
        <button class="btn" id="bedit">${icon('i-edit')}Jumlah / satuan <kbd>F4</kbd></button>
        <button class="btn danger-outline wide" id="bdel">${icon('i-trash')}Hapus barang <kbd>Del</kbd></button>
      </div>
      <button class="btn primary block pay" id="paybtn">${icon('i-wallet')}BAYAR <kbd>F9</kbd></button>
      <div class="small" id="payreason" style="color:var(--danger);font-weight:600"></div>
    </div>
  </div></section>`;
  if (!api.isOnline()) document.body.classList.add('is-offline');
  $('#bmenu').onclick = () => openMenu();
  $('#bsearch').onclick = () => { clearScan(); openSearch(); };
  $('#bedit').onclick = () => openEdit();
  $('#bdel').onclick = () => deleteSelected();
  $('#paybtn').onclick = () => openPay();
  const scan = $('#scan');
  scan.addEventListener('keydown', onScanKey);
  $('#cart').addEventListener('click', (e) => {
    const add = e.target.closest('[data-add]');
    if (add) { addHintQty(+add.dataset.add); return; }
    const tr = e.target.closest('tr[data-i]');
    if (tr) { S.sel = +tr.dataset.i; renderCart(); focusScan(); }
  });
  renderAll();
  reprice();
  focusScan();
  startTimers();
}

export function focusScan() {
  const s = $('#scan');
  if (s && !dialogOpen()) s.focus();
}

// Ketikan saat fokus hilang dialihkan ke kolom scan.
document.addEventListener('keydown', (e) => {
  if (!$('#pos')) return;
  const k = e.key;
  if (k === 'F5' || (e.ctrlKey && (k === 'r' || k === 'R'))) { e.preventDefault(); return; }
  if (S.pendingKeys != null && k.length === 1 && !e.ctrlKey && !e.altKey) { e.preventDefault(); S.pendingKeys += k; return; }
  if (dialogOpen() || $('#done')) {
    if (['F2', 'F4', 'F8', 'F9', 'F10'].indexOf(k) >= 0) e.preventDefault();
    redirectToDialog(e);
    return;
  }
  const map = { F2: openSearch, F4: openEdit, F8: openMember, F9: openPay, F10: openMenu };
  if (map[k]) { e.preventDefault(); clearScan(); map[k](); return; }
  if (k === 'Delete') { e.preventDefault(); deleteSelected(); return; }
  if (k === 'ArrowUp' || k === 'ArrowDown') {
    e.preventDefault();
    if (!S.lines.length) return;
    S.sel = Math.max(0, Math.min(S.lines.length - 1, (S.sel < 0 ? S.lines.length - 1 : S.sel) + (k === 'ArrowUp' ? -1 : 1)));
    renderCart();
    return;
  }
  if (k === 'Escape') { setQtyFirst(0); return; }
  const scan = $('#scan');
  if (scan && document.activeElement !== scan && k.length === 1 && !e.ctrlKey && !e.altKey) {
    scan.focus();
  }
});
// Kolom scan dikosongkan setiap dialog dibuka supaya sisa ketikan tidak terbaca sebagai barcode.
function clearScan() {
  const s = $('#scan');
  if (s) { s.value = ''; if (document.activeElement === s) s.blur(); }
}

// Ketikan yang jatuh di luar dialog yang sedang terbuka (mis. kolom scan, karena kasir mengetik
// cepat setelah F2) dipindahkan ke kolom isian pertama di dialog itu, pada event yang sama.
function redirectToDialog(e) {
  const k = e.key;
  if (k.length !== 1 || e.ctrlKey || e.altKey || e.metaKey) return;
  const ovs = document.querySelectorAll('.overlay');
  const ov = ovs[ovs.length - 1];
  if (!ov || ov.id === 'done' || ov.contains(document.activeElement)) return;
  const inp = ov.querySelector('input:not([type=checkbox]):not([type=radio]):not([type=hidden]):not([disabled]), textarea:not([disabled])');
  if (inp) inp.focus();
}

document.addEventListener('click', () => setTimeout(() => { if (!dialogOpen() && document.activeElement === document.body) focusScan(); }, 0));

function setQtyFirst(n) {
  S.qtyFirst = n;
  const chip = $('#qchip');
  if (!chip) return;
  chip.textContent = n ? `JUMLAH ${num(n)} ×` : '';
  $('#pos').classList.toggle('has-qty', !!n);
}

// Tambah jumlah sesuai saran promo beli X gratis Y (tombol di keranjang atau tombol +).
function addHintQty(i) {
  const l = S.lines[i];
  const p = S.priced && S.priced.lines[i];
  const h = p && p.promo_hint;
  if (!l || !h || l.open) return false;
  l.qty += h.add_qty;
  S.sel = i;
  flashKey = l.key;
  showLast('ok', `${icon('i-check')} ${esc(l.name)} + ${num(h.add_qty)}${h.free ? ' (gratis)' : ''}`);
  changed();
  focusScan();
  return true;
}

function onScanKey(e) {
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
}

// ---------------- Pesan di bawah kolom scan ----------------
let undoTimer = null;
function showLast(kind, html, action) {
  const box = $('#last');
  if (!box) return;
  box.innerHTML = '';
  if (!html) return;
  const m = el('div.msg.' + kind, { html });
  if (action) {
    const b = el('button.btn', { type: 'button', text: action.label });
    b.onclick = (e) => { e.stopPropagation(); action.fn(); };
    m.appendChild(b);
  }
  box.appendChild(m);
}
export { showLast };

// ---------------- Menambah barang ----------------
async function scanCode(code) {
  if (S.shift && S.shift.status === 'closing') return;
  try {
    const r = await api.get('/kasir/lookup/' + encodeURIComponent(code));
    const qty = S.qtyFirst || 1;
    setQtyFirst(0);
    if (r.type === 'bundle') addBundle(r.bundle, qty);
    else addUnit(r.unit, qty);
  } catch (err) {
    if (err.status === 404) {
      beep('error');
      showLast('err', `${icon('i-x')} Barang tidak ditemukan: <b>${esc(code)}</b>. Cari dengan nama (F2) atau panggil Supervisi.`);
    } else {
      beep('error');
      showLast('err', esc(err.message));
    }
  }
}

// addUnit menambah satuan ke keranjang. u: {unit_id, name, unit_name, factor, open, price}
export function addUnit(u, qty) {
  if (!u.active && u.active !== undefined) {
    beep('error');
    showLast('err', `${icon('i-x')} ${esc(u.name)} sudah tidak dijual. Panggil Supervisi.`);
    return;
  }
  if (u.open) { openOpenPrice(u, qty); return; }
  const i = S.lines.findIndex((l) => l.unit_id === u.unit_id && !l.open);
  if (i >= 0) {
    S.lines[i].qty += qty;
    S.sel = i;
  } else {
    S.lines.push({ key: ++keySeq, unit_id: u.unit_id, qty, name: u.name, unit_name: u.unit_name, factor: u.factor, open: false, kind: u.kind });
    S.sel = S.lines.length - 1;
  }
  flashKey = S.lines[S.sel].key;
  const label = esc(u.name) + (u.factor > 1 ? ` · <b>${esc(unitLabel(u.unit_name, u.factor))}</b>` : '');
  showLast('ok', `${icon('i-check')} ${label}${qty > 1 ? ' × ' + num(qty) : ''} · ${rupiah(u.price)}`);
  changed();
}

function addBundle(b, sets) {
  if (!b.active) {
    beep('error');
    showLast('err', `${icon('i-x')} Paket ${esc(b.name)} tidak aktif.`);
    return;
  }
  for (const it of b.items) {
    const i = S.lines.findIndex((l) => l.unit_id === it.unit_id && !l.open);
    if (i >= 0) S.lines[i].qty += it.qty * sets;
    else S.lines.push({ key: ++keySeq, unit_id: it.unit_id, qty: it.qty * sets, name: it.name, unit_name: it.unit_name, factor: it.factor, open: false });
  }
  S.sel = S.lines.length - 1;
  showLast('ok', `${icon('i-check')} PAKET ${esc(b.name)}${sets > 1 ? ' × ' + sets : ''} · ${rupiah(b.price * sets)}`);
  changed();
}

// Barang harga diisi kasir (desain 4e, SA 05 §7): dua kolom terhubung, Berat/jumlah ⇄ Total harga.
// Satuan jual u (mis. kg isi 1.000 g, Rp25.000). Yang dikirim ke server hanya kolom
// yang terakhir diketik: open_total atau open_base_qty.
export function openQtyText(base, factor, unit) {
  const f = factor || 1;
  const v = Math.round((base / f) * 1000) / 1000;
  return String(v).replace('.', ',') + (unit ? ' ' + unit : '');
}
function parseWeight(s) {
  const t = String(s || '').replace(/[^\d.,]/g, '').replace(/\./g, '').replace(',', '.');
  const v = parseFloat(t);
  return isFinite(v) ? v : 0;
}
function openOpenPrice(u, qty, editIndex) {
  const line = editIndex != null ? S.lines[editIndex] : null;
  const f = u.factor || 1;
  const price = u.price || 0;
  const d = openDialog({ title: '', width: 680, onClose: focusScan });
  d.box.querySelector('h2 > span').innerHTML = (`${esc(u.name)} <span class="muted" style="font-size:var(--fs-base);font-weight:600">${rupiah(price)} / ${esc(u.unit_name)}</span>`);
  d.body.innerHTML = `<div class="hint">Ketik salah satu, yang lain terisi sendiri</div>
    <div class="open-grid">
      <label class="field"><span>Berat / jumlah (${esc(u.unit_name)})</span><input name="w" class="open-in" inputmode="decimal" autocomplete="off"></label>
      <span class="open-swap">⇄</span>
      <label class="field"><span>Total harga</span><input name="total" class="open-in" autocomplete="off"></label>
    </div>
    <div class="msg err hidden" id="operr"></div>
    <div class="actions"><button class="btn" id="ocancel">Batal <kbd>Esc</kbd></button><button class="btn primary" data-primary id="ook">${line ? 'SIMPAN' : 'TAMBAHKAN'} <kbd>Enter</kbd></button></div>`;
  const w = $('[name=w]', d.body);
  const t = moneyInput($('[name=total]', d.body));
  let mode = 'total';
  const setMode = (m) => {
    mode = m;
    t.classList.toggle('calc', m !== 'total');
    w.classList.toggle('calc', m === 'total');
  };
  const fromTotal = () => {
    const tot = parseMoney(t.value);
    w.value = tot && price ? openQtyText(Math.round(tot * f / price), f, '') : '';
  };
  const fromWeight = () => {
    const base = Math.round(parseWeight(w.value) * f);
    t.value = base && price ? num(Math.round(base * price / f)) : '';
  };
  t.addEventListener('input', () => { setMode('total'); fromTotal(); });
  w.addEventListener('input', () => { setMode('qty'); fromWeight(); });
  if (line) {
    if (line.open_base_qty) { w.value = openQtyText(line.open_base_qty, f, ''); setMode('qty'); fromWeight(); }
    else { t.value = num(line.open_total); setMode('total'); fromTotal(); }
  } else if (qty > 1) { w.value = String(qty); setMode('qty'); fromWeight(); }
  else setMode('total');
  (mode === 'qty' ? w : t).focus();
  const err = (m, el) => { const b = $('#operr', d.body); b.textContent = m; b.classList.remove('hidden'); beep('error'); el.focus(); };
  $('#ocancel', d.body).onclick = () => closeDialog();
  $('#ook', d.body).onclick = () => {
    let data;
    if (mode === 'total') {
      const tot = parseMoney(t.value);
      if (!tot) return err('Total harga harus diisi', t);
      if (Math.round(tot * f / price) < 1) return err('Jumlah terlalu kecil', t);
      data = { open_total: tot, open_base_qty: 0 };
    } else {
      const base = Math.round(parseWeight(w.value) * f);
      if (!base) return err('Berat / jumlah harus diisi', w);
      if (Math.round(base * price / f) < 1) return err('Jumlah terlalu kecil', w);
      data = { open_base_qty: base, open_total: 0 };
    }
    if (line) Object.assign(line, data);
    else {
      S.lines.push(Object.assign({ key: ++keySeq, unit_id: u.unit_id, name: u.name, unit_name: u.unit_name, factor: f, open: true, price }, data));
      S.sel = S.lines.length - 1;
      const tot = data.open_total || Math.round(data.open_base_qty * price / f);
      const base = data.open_base_qty || Math.round(data.open_total * f / price);
      showLast('ok', `${icon('i-check')} ${esc(u.name)} · ${openQtyText(base, f, u.unit_name)} · ${rupiah(tot)}`);
    }
    flashKey = S.lines[S.sel].key;
    closeDialog();
    changed();
  };
}

function deleteSelected() {
  if (S.sel < 0 || !S.lines[S.sel]) return;
  const removed = S.lines.splice(S.sel, 1)[0];
  const at = S.sel;
  S.sel = Math.min(at, S.lines.length - 1);
  changed();
  clearTimeout(undoTimer);
  showLast('warn', `${esc(removed.name)} dihapus dari keranjang.`, { label: 'Urungkan', fn: () => {
    S.lines.splice(at, 0, removed);
    S.sel = at;
    showLast('', '');
    changed();
    focusScan();
  } });
  undoTimer = setTimeout(() => { const m = $('#last .msg.warn'); if (m) showLast('', ''); }, 5000);
}

// ---------------- Hitung harga ----------------
let priceTimer = null;
let priceSeq = 0;
let flashKey = 0;
function changed() {
  saveCart();
  renderCart();
  clearTimeout(priceTimer);
  priceTimer = setTimeout(reprice, 150);
}
export { changed };

export async function reprice() {
  const seq = ++priceSeq;
  if (!S.lines.length) { S.priced = null; S.priceError = ''; renderAll(); return; }
  try {
    const r = await api.post('/kasir/cart/price', { member_id: S.member ? S.member.id : null, lines: cartLines() });
    if (seq !== priceSeq) return;
    S.priced = r;
    S.priceError = '';
  } catch (err) {
    if (seq !== priceSeq) return;
    S.priced = null;
    S.priceError = err.message;
    if (err.status !== 0) { beep('error'); showLast('err', esc(err.message)); }
  }
  renderAll();
}

export function cartLines() {
  return S.lines.map((l) => {
    if (!l.open) return { unit_id: l.unit_id, qty: l.qty };
    return l.open_base_qty ? { unit_id: l.unit_id, open_base_qty: l.open_base_qty } : { unit_id: l.unit_id, open_total: l.open_total };
  });
}

// ---------------- Tampilan keranjang ----------------
function renderAll() {
  renderCart();
  renderSide();
}

function lineView(i) {
  const l = S.lines[i];
  const p = S.priced && S.priced.lines[i];
  if (!p) return { qty: l.qty, price: l.open ? l.price : null, sub: l.open && l.open_total ? l.open_total : null, badges: [], normal: null, free: 0 };
  const promoNoBundle = p.promo_discount - (p.bundle_discount || 0);
  const sub = p.gross - promoNoBundle;
  const price = p.open_price ? p.unit_price : Math.round(sub / p.qty);
  return { qty: p.qty, price, sub, badges: p.badges || [], normal: price !== p.unit_price && !p.open_price ? p.unit_price : null, free: p.free_qty, p };
}

function renderCart() {
  const tb = $('#cart');
  if (!tb) return;
  $('#cartbox').classList.toggle('is-empty', !S.lines.length);
  $('#pos').classList.toggle('is-empty', !S.lines.length);
  const rows = [];
  S.lines.forEach((l, i) => {
    const v = lineView(i);
    const unit = l.factor > 1 && !l.open ? ` <span class="unit">${esc(unitLabel(l.unit_name, l.factor))}</span>` : '';
    let badges = v.badges.filter((b) => b !== 'HARGA DIISI').map((b) => `<span class="badge promo">${esc(b)}</span>`).join('');
    if (l.open) badges += '<span class="badge manual">HARGA DIISI</span>';
    const kind = (v.p && v.p.kind) || l.kind;
    if (kind === 'recipe') badges += '<span class="badge muted">RACIKAN</span>';
    else if (kind === 'coin') badges += '<span class="badge muted">KOIN</span>';
    const small = v.normal != null ? `<small>harga normal <s>${num(v.normal)}</s></small>` : '';
    const qtyTxt = l.open ? (v.p ? esc(openQtyText(v.p.qty, v.p.price_per || 1, l.unit_name)) : '…') : num(v.qty);
    const cls = [i === S.sel ? 'sel' : '', l.key === flashKey ? 'new' : ''].join(' ');
    const star = v.p && v.p.vat_rate_bp > 0 ? '<span class="vstar" title="kena PPN">*</span>' : '';
    rows.push(`<tr data-i="${i}" class="${cls}"><td>${i + 1}</td><td class="name">${esc(l.name)}${star}${unit}${badges}${small}</td>
      <td class="num"><span class="q">${qtyTxt}</span></td><td class="num">${v.price == null ? '…' : num(v.price)}</td><td class="num sub">${v.sub == null ? '…' : num(v.sub)}</td></tr>`);
    if (v.free) rows.push(`<tr class="free"><td></td><td class="name">↳ ${esc(l.name)} · gratis</td><td class="num">${num(v.free)}</td><td class="num">0</td><td class="num">0</td></tr>`);
    const h = v.p && v.p.promo_hint;
    if (h) rows.push(`<tr class="phint${h.free ? ' isfree' : ''}"><td></td><td colspan="4"><div class="ph"><span class="pt">${icon('i-tag')} ${esc(h.text)}</span>`
      + `<button type="button" class="btn" data-add="${i}" data-n="${h.add_qty}">+${num(h.add_qty)} ${esc(l.name)}${h.free ? ' (gratis)' : ''}${i === S.sel ? ' <kbd>+</kbd>' : ''}</button></div></td></tr>`);
  });
  if (S.priced) {
    for (const b of S.priced.bundles || []) {
      rows.push(`<tr class="bundle"><td></td><td class="name">PAKET ${esc(b.name)} ×${num(b.sets)}</td><td></td><td></td><td class="num">−${num(b.discount)}</td></tr>`);
    }
  }
  if (S.priced && S.priced.vat_amount > 0 && S.lines.length) rows.push(`<tr class="vnote"><td></td><td colspan="4">* kena ${esc(S.priced.vat_label || 'PPN')}</td></tr>`);
  tb.innerHTML = rows.join('');
  const sel = tb.querySelector('tr.sel');
  if (sel) sel.scrollIntoView({ block: 'nearest' });
  if (flashKey) setTimeout(() => { flashKey = 0; const n = tb.querySelector('tr.new'); if (n) n.classList.remove('new'); }, 1000);
}

function renderSide() {
  const mbox = $('#mbox');
  if (!mbox) return;
  const p = S.priced;
  if (S.member) {
    mbox.className = 'member-box has';
    let hint = '';
    const h = p && p.member_hint;
    if (h) {
      if (h.need_more > 0) hint = `Belanja ${rupiah(h.need_more)} lagi untuk ${esc(h.next_benefit)}`;
      else if (h.current) hint = `Dapat ${esc(h.current)}`;
    }
    mbox.innerHTML = `<div class="row"><span><span class="badge member">MEMBER</span> <b>${esc(S.member.name)}</b></span><button class="btn ghost" id="mlepas" style="min-height:36px;font-size:var(--fs-sm)">Lepas</button></div>${hint ? `<div class="hint-member">${hint}</div>` : ''}`;
    $('#mlepas').onclick = () => { S.member = null; changed(); focusScan(); };
  } else {
    mbox.className = 'member-box';
    mbox.innerHTML = `${icon('i-user')}<span class="grow muted">Belum ada member</span><button class="btn" id="mset" style="min-height:44px;font-size:var(--fs-sm)">Member <kbd>F8</kbd></button>`;
    $('#mset').onclick = () => openMember();
  }
  const count = p ? p.item_count : S.lines.reduce((a, l) => a + (l.open ? 1 : l.qty), 0);
  const sums = [`<div class="row"><span class="muted">Jumlah barang</span><b class="num">${num(count)}</b></div>`];
  if (p) {
    sums.push(`<div class="row"><span class="muted">Subtotal</span><span class="num">${rupiah(p.gross_total)}</span></div>`);
    if (p.promo_discount) sums.push(`<div class="row" style="color:var(--primary);font-weight:600"><span>Hemat</span><span class="num">−${rupiah(p.promo_discount)}</span></div>`);
    if (p.member_discount) sums.push(`<div class="row" style="color:var(--info);font-weight:600"><span>Diskon member</span><span class="num">−${rupiah(p.member_discount)}</span></div>`);
    if (p.vat_amount) sums.push(`<div class="row"><span class="muted">${esc(vatText(p))}</span><span class="num">${rupiah(p.vat_amount)}</span></div>`);
  }
  $('#sums').innerHTML = sums.join('');
  $('#total').innerHTML = `<small>Rp</small>${num(p ? p.total : 0)}`;
  updatePayState();
}

export function updatePayState() {
  const btn = $('#paybtn');
  if (!btn) return;
  let reason = '';
  if (!api.isOnline()) reason = 'Bayar belum bisa: server tidak terhubung.';
  else if (!S.lines.length) reason = '';
  else if (S.priceError) reason = 'Bayar belum bisa: ' + S.priceError;
  else if (!S.priced) reason = 'Menghitung harga…';
  btn.disabled = !S.lines.length || !!reason;
  $('#payreason').textContent = reason;
}

// ---------------- F2 Cari barang ----------------
function openSearch() {
  const d = openDialog({ title: 'Cari Barang', width: 720, onClose: focusScan });
  d.body.innerHTML = `<input class="scan" name="q" placeholder="Ketik nama barang (minimal 2 huruf)" style="height:56px;padding-left:16px" autocomplete="off" data-noenter="1">
    <div class="list" id="sres"></div><div class="hint">↑ ↓ pilih · Enter tambahkan · Esc batal</div>`;
  const q = $('[name=q]', d.body);
  const list = $('#sres', d.body);
  let items = [];
  let sel = 0;
  let t = null;
  const render = () => {
    list.innerHTML = items.map((it, i) => {
      const label = it.type === 'bundle' ? `<span class="badge promo">PAKET</span> <b>${esc(it.name)}</b>` :
        `<b>${esc(it.name)}</b> · ${esc(unitLabel(it.unit_name, it.factor))}${it.open ? ' <span class="badge manual">HARGA DIISI</span>' : ''}${it.kind === 'recipe' ? ' <span class="badge muted">RACIKAN</span>' : it.kind === 'coin' ? ' <span class="badge muted">KOIN</span>' : ''}`;
      return `<div class="it ${i === sel ? 'sel' : ''}" data-i="${i}"><span>${label}</span><span class="num">${rupiah(it.price)}</span></div>`;
    }).join('') || (q.value.trim().length >= 2 ? '<div class="muted">Tidak ada barang dengan nama itu.</div>' : '');
    const s = list.querySelector('.sel');
    if (s) s.scrollIntoView({ block: 'nearest' });
  };
  const pick = async (i) => {
    const it = items[i];
    if (!it) return;
    const qty = S.qtyFirst || 1;
    setQtyFirst(0);
    closeDialog();
    if (it.type === 'bundle') {
      try {
        const r = await api.get('/kasir/bundles/' + it.bundle_id);
        addBundle(r.bundle, qty);
      } catch (e) { beep('error'); showLast('err', `${icon('i-x')} Paket gagal ditambahkan: ${esc(e.message)}`); }
    } else {
      const u = await api.get('/kasir/units/' + it.unit_id);
      addUnit(u, qty);
    }
  };
  q.addEventListener('input', () => {
    clearTimeout(t);
    t = setTimeout(async () => {
      const v = q.value.trim();
      if (v.length < 2) { items = []; render(); return; }
      try { items = await api.get('/kasir/products?q=' + encodeURIComponent(v)); } catch (e) { items = []; }
      sel = 0;
      render();
    }, 150);
  });
  q.addEventListener('keydown', (e) => {
    if (e.key === 'ArrowDown') { e.preventDefault(); sel = Math.min(items.length - 1, sel + 1); render(); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); sel = Math.max(0, sel - 1); render(); }
    else if (e.key === 'Enter') { e.preventDefault(); pick(sel); }
  });
  list.addEventListener('click', (e) => { const it = e.target.closest('[data-i]'); if (it) pick(+it.dataset.i); });
  q.focus();
}

// ---------------- F4 Ubah jumlah & satuan ----------------
async function openEdit() {
  if (S.sel < 0 || !S.lines[S.sel]) { showLast('warn', 'Pilih barang di keranjang dulu (↑ ↓).'); return; }
  const idx = S.sel;
  const line = S.lines[idx];
  if (line.open) { openOpenPrice({ unit_id: line.unit_id, name: line.name, unit_name: line.unit_name, factor: line.factor, price: line.price || 0 }, 0, idx); return; }
  let info;
  S.pendingKeys = ''; // ketikan selama data dimuat ditampung lalu dimasukkan ke kolom jumlah
  try { info = await api.get('/kasir/units/' + line.unit_id); } catch (e) { S.pendingKeys = null; toast(e.message, 'err'); return; }
  const units = info.units || [];
  let unitId = line.unit_id;
  const d = openDialog({ title: line.name, width: 640, onClose: focusScan });
  d.body.innerHTML = `<div class="hint">Satuan (← → untuk pindah)</div>
    <div class="units" id="eunits"></div>
    <div class="hint">Jumlah</div>
    <div class="stepper"><button class="btn" id="eminus" type="button">−</button><input id="eqty" inputmode="numeric"><button class="btn" id="eplus" type="button">+</button></div>
    <div class="row"><span>Subtotal</span><b class="num" id="esub" style="font-size:var(--fs-lg)"></b></div>
    <div class="msg warn hidden" id="ezero">Barang akan dihapus dari keranjang</div>
    <div class="actions"><button class="btn primary" data-primary id="eok">SIMPAN <kbd>Enter</kbd></button></div>`;
  const qIn = $('#eqty', d.body);
  qIn.value = line.qty;
  const draw = () => {
    $('#eunits', d.body).innerHTML = units.map((u) => `<button type="button" class="btn ${u.unit_id === unitId ? 'on' : ''}" data-u="${u.unit_id}">${esc(unitLabel(u.unit_name, u.factor))}<span class="small">${rupiah(u.price)}</span></button>`).join('');
    const u = units.find((x) => x.unit_id === unitId) || {};
    const q = parseInt(qIn.value, 10) || 0;
    $('#esub', d.body).textContent = rupiah((u.price || 0) * q);
    $('#ezero', d.body).classList.toggle('hidden', q > 0);
  };
  draw();
  $('#eunits', d.body).onclick = (e) => { const b = e.target.closest('[data-u]'); if (b) { unitId = +b.dataset.u; draw(); qIn.focus(); } };
  $('#eminus', d.body).onclick = () => { qIn.value = Math.max(0, (parseInt(qIn.value, 10) || 0) - 1); draw(); };
  $('#eplus', d.body).onclick = () => { qIn.value = (parseInt(qIn.value, 10) || 0) + 1; draw(); };
  qIn.addEventListener('input', () => { qIn.value = qIn.value.replace(/\D/g, ''); draw(); });
  qIn.addEventListener('keydown', (e) => {
    if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
      e.preventDefault();
      const i = units.findIndex((u) => u.unit_id === unitId);
      const n = units[Math.max(0, Math.min(units.length - 1, i + (e.key === 'ArrowLeft' ? -1 : 1)))];
      if (n) { unitId = n.unit_id; draw(); }
    } else if (e.key === 'ArrowUp') { e.preventDefault(); $('#eplus', d.body).click(); }
    else if (e.key === 'ArrowDown') { e.preventDefault(); $('#eminus', d.body).click(); }
  });
  $('#eok', d.body).onclick = () => {
    const q = parseInt(qIn.value, 10) || 0;
    if (q <= 0) {
      S.lines.splice(idx, 1);
      S.sel = Math.min(idx, S.lines.length - 1);
    } else {
      const u = units.find((x) => x.unit_id === unitId);
      const other = S.lines.findIndex((l, i) => i !== idx && l.unit_id === unitId && !l.open);
      if (other >= 0) {
        S.lines[other].qty += q;
        S.lines.splice(idx, 1);
        S.sel = other > idx ? other - 1 : other;
      } else {
        Object.assign(line, { unit_id: unitId, qty: q, unit_name: u.unit_name, factor: u.factor });
      }
    }
    closeDialog();
    changed();
  };
  qIn.focus(); qIn.select();
  if (S.pendingKeys) { qIn.value = S.pendingKeys; qIn.dispatchEvent(new Event('input', { bubbles: true })); }
  S.pendingKeys = null;
}

// ---------------- F8 Member ----------------
function openMember() {
  const d = openDialog({ title: 'Member', width: 600, onClose: focusScan });
  d.body.innerHTML = `<label class="field"><span>Nomor HP member</span><input name="phone" inputmode="tel" class="big-input" autocomplete="off"></label>
    <div id="mres"></div>
    <div class="actions" id="mact"><button class="btn primary" data-primary id="mfind">CARI <kbd>Enter</kbd></button></div>`;
  const ph = $('[name=phone]', d.body);
  const res = $('#mres', d.body);
  const act = $('#mact', d.body);
  let found = null;
  ph.addEventListener('input', () => { found = null; res.innerHTML = ''; act.innerHTML = '<button class="btn primary" data-primary id="mfind">CARI <kbd>Enter</kbd></button>'; $('#mfind', d.body).onclick = find; });
  const use = () => { S.member = found; closeDialog(); changed(); };
  const find = async () => {
    const v = ph.value.trim();
    if (!v) return;
    try {
      found = await api.get('/kasir/members/by-phone/' + encodeURIComponent(v));
      res.innerHTML = `<div class="msg ok">${icon('i-check')} ${esc(found.name)} · ${esc(found.phone)}</div>`;
      act.innerHTML = '<button class="btn primary" data-primary id="muse">PAKAI MEMBER INI <kbd>Enter</kbd></button>';
      $('#muse', d.body).onclick = use;
    } catch (err) {
      if (err.status !== 404) { res.innerHTML = `<div class="msg err">${esc(err.message)}</div>`; return; }
      res.innerHTML = `<div class="msg warn">Nomor ${esc(v)} belum terdaftar.</div>`;
      act.innerHTML = can('member.create') ? '<button class="btn" id="mnew">Daftarkan member baru</button>' : '';
      if (can('member.create')) $('#mnew', d.body).onclick = () => registerMember(v);
    }
  };
  $('#mfind', d.body).onclick = find;
  ph.focus();
}

function registerMember(phone) {
  const d = openDialog({ title: 'Daftar member baru', width: 600, onClose: focusScan });
  d.body.innerHTML = `<label class="field"><span>Nama</span><input name="name" class="big-input"></label>
    <label class="field"><span>Nomor HP</span><input name="phone" class="big-input" value="${esc(phone)}"></label>
    <div class="msg err hidden" id="rerr"></div>
    <div class="actions"><button class="btn primary" data-primary id="rok">DAFTARKAN &amp; PAKAI <kbd>Enter</kbd></button></div>`;
  $('[name=name]', d.body).focus();
  $('#rok', d.body).onclick = async () => {
    try {
      const m = await api.post('/kasir/members', { name: $('[name=name]', d.body).value.trim(), phone: $('[name=phone]', d.body).value.trim() });
      S.member = { id: m.id, name: m.name, phone: m.phone };
      closeDialog();
      toast('Member ' + m.name + ' terdaftar');
      changed();
    } catch (err) {
      const b = $('#rerr', d.body); b.textContent = err.message; b.classList.remove('hidden');
    }
  };
}

// ---------------- F9 Bayar ----------------
function quickAmounts(total) {
  const out = [];
  for (const step of [5000, 10000, 20000, 50000, 100000]) {
    const v = Math.ceil(total / step) * step;
    if (v > total && out.indexOf(v) < 0) out.push(v);
    if (out.length >= 3) break;
  }
  return out;
}

// vatText: "PPN 11%" (label & tarif dari pengaturan, tarif tersimpan di hasil hitung).
function vatText(p) {
  const r = p.vat_rate_bp || 0;
  return `${p.vat_label || 'PPN'} ${String(r / 100).replace('.', ',')}%`;
}

export function newClientRef() {
  return Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 10) + '-' + (S.user ? S.user.station_code : '');
}

function openPay() {
  updatePayState();
  if ($('#paybtn').disabled || !S.priced) return;
  const total = S.priced.total;
  if (!S.clientRef) S.clientRef = newClientRef();
  let method = 'cash';
  const d = openDialog({ title: 'Bayar', width: 760, onClose: focusScan });
  const pp = S.priced;
  const brk = [`Subtotal ${rupiah(pp.gross_total)}`];
  if (pp.promo_discount) brk.push(`Hemat −${rupiah(pp.promo_discount)}`);
  if (pp.member_discount) brk.push(`Diskon member −${rupiah(pp.member_discount)}`);
  if (pp.vat_amount) brk.push(`${vatText(pp)} ${rupiah(pp.vat_amount)}`);
  d.body.innerHTML = `${brk.length > 1 ? `<div class="small muted" style="text-align:right">${esc(brk.join(' · '))}</div>` : ''}<div class="row" style="align-items:baseline"><span>Total belanja</span><b style="font-size:var(--fs-xl)" class="num">${rupiah(total)}</b></div>
    <div class="methods" id="methods">
      <button type="button" class="btn" data-m="cash">${icon('i-cash')}TUNAI <kbd>1</kbd></button>
      <button type="button" class="btn" data-m="qris">${icon('i-qr')}QRIS <kbd>2</kbd></button>
      <button type="button" class="btn" data-m="transfer">${icon('i-bank')}TRANSFER <kbd>3</kbd></button>
      <button type="button" class="btn" data-m="debt">${icon('i-note')}UTANG <kbd>4</kbd></button>
    </div>
    <div id="pcash" style="display:grid;gap:16px">
      <label class="field"><span>Uang diterima</span><input name="cash" class="big-input" autocomplete="off"></label>
      <div class="quick">${['<button type="button" class="btn" data-q="' + total + '">Uang pas</button>'].concat(quickAmounts(total).map((v) => `<button type="button" class="btn" data-q="${v}">${rupiah(v)}</button>`)).join('')}</div>
      <div class="change"><span style="font-size:var(--fs-lg);font-weight:700" id="clabel">KEMBALIAN</span><b id="change">Rp0</b></div>
    </div>
    <div id="pnon" class="msg warn hidden" style="font-size:var(--fs-lg)">Pastikan pembayaran sudah masuk sebelum lanjut.</div>
    <div id="pdebt" class="hidden" style="display:grid;gap:16px">
      <div style="display:grid;grid-template-columns:3fr 2fr;gap:8px">
        <label class="field"><span>Nama pembeli (wajib)</span><input name="dname" autocomplete="off" data-noenter="1"></label>
        <label class="field"><span>Nomor HP (boleh kosong)</span><input name="dphone" inputmode="tel" autocomplete="off"></label></div>
      <div class="suggest hidden" id="dsug"></div>
      <div class="msg warn" id="dinfo"></div>
    </div>
    <div class="msg err hidden" id="perr"></div>
    <button type="button" class="btn primary block pay" data-primary id="pfinish"></button>`;
  const cash = moneyInput($('[name=cash]', d.body));
  const dname = $('[name=dname]', d.body);
  const dphone = $('[name=dphone]', d.body);
  if (S.member) { dname.value = S.member.name; dphone.value = S.member.phone; }
  const finish = $('#pfinish', d.body);
  const update = () => {
    d.body.querySelectorAll('#methods .btn').forEach((b) => b.classList.toggle('on', b.dataset.m === method));
    $('#pcash', d.body).classList.toggle('hidden', method !== 'cash');
    $('#pnon', d.body).classList.toggle('hidden', method !== 'qris' && method !== 'transfer');
    $('#pdebt', d.body).classList.toggle('hidden', method !== 'debt');
    let ok = true;
    if (method === 'cash') {
      const empty = !cash.value.trim();
      const v = parseMoney(cash.value) || 0;
      const diff = v - total;
      const box = $('#change', d.body).parentElement;
      $('#clabel', d.body).textContent = empty ? 'Ketik uang yang diterima' : diff < 0 ? 'UANG KURANG' : 'KEMBALIAN';
      $('#change', d.body).textContent = empty ? '' : rupiah(Math.abs(diff));
      box.classList.toggle('idle', empty);
      box.classList.toggle('short', !empty && diff < 0);
      ok = v >= total;
      finish.innerHTML = 'SELESAI &amp; CETAK STRUK <kbd>Enter</kbd>';
    } else if (method === 'debt') {
      const n = dname.value.trim();
      $('#dinfo', d.body).innerHTML = n ? `Dicatat sebagai <b>utang ${esc(n)} ${rupiah(total)}</b>. Tidak ada uang masuk ke laci. Struk dicetak 2 lembar: pembeli dan toko.` : 'Ketik nama pembeli yang berutang.';
      ok = !!n;
      finish.innerHTML = 'CATAT UTANG &amp; CETAK 2 STRUK <kbd>Enter</kbd>';
    } else {
      finish.innerHTML = 'SUDAH DITERIMA, SELESAI <kbd>Enter</kbd>';
    }
    finish.disabled = !ok;
  };
  const setMethod = (m) => {
    method = m;
    update();
    (m === 'cash' ? cash : m === 'debt' ? (dname.value ? dphone : dname) : finish).focus();
  };
  $('#methods', d.body).onclick = (e) => { const b = e.target.closest('[data-m]'); if (b) setMethod(b.dataset.m); };
  d.body.querySelector('.quick').onclick = (e) => { const b = e.target.closest('[data-q]'); if (b) { cash.value = num(+b.dataset.q); update(); finish.focus(); } };
  cash.addEventListener('input', update);
  let st = null;
  dname.addEventListener('input', () => {
    update();
    clearTimeout(st);
    st = setTimeout(async () => {
      const v = dname.value.trim();
      const box = $('#dsug', d.body);
      if (v.length < 2) { box.classList.add('hidden'); return; }
      try {
        const list = await api.get('/kasir/debtors/suggest?q=' + encodeURIComponent(v));
        box.innerHTML = list.map((x, i) => `<div data-i="${i}"><b>${esc(x.name)}</b> ${esc(x.phone || '')} <span class="muted small">· utang ${rupiah(x.open_total)}</span></div>`).join('');
        box.classList.toggle('hidden', !list.length);
        box.onclick = (e) => { const it = e.target.closest('[data-i]'); if (!it) return; const x = list[+it.dataset.i]; dname.value = x.name; dphone.value = x.phone || ''; box.classList.add('hidden'); update(); };
      } catch (e) { box.classList.add('hidden'); }
    }, 200);
  });
  dname.addEventListener('keydown', (e) => { if (e.key === 'Enter') { e.preventDefault(); dphone.focus(); } });
  d.overlay.addEventListener('keydown', (e) => {
    if (e.target.tagName === 'INPUT' && e.target !== finish && method !== 'cash' && method !== 'debt') return;
    if (e.target.tagName === 'INPUT' && (e.target === dname || e.target === dphone || e.target === cash)) return;
    const m = { 1: 'cash', 2: 'qris', 3: 'transfer', 4: 'debt' }[e.key];
    if (m) { e.preventDefault(); setMethod(m); }
  });
  cash.addEventListener('keydown', (e) => {
    // Angka 1-4 diketik di kolom uang = uang, bukan pilihan cara bayar.
    if (!cash.value && ['2', '3', '4'].indexOf(e.key) >= 0 && e.altKey) { e.preventDefault(); }
  });
  finish.onclick = () => submitSale(d, method, { cash: parseMoney(cash.value) || 0, name: dname.value.trim(), phone: dphone.value.trim() });
  setMethod('cash');
}

async function submitSale(d, method, v) {
  const finish = $('#pfinish', d.body);
  const errBox = $('#perr', d.body);
  finish.disabled = true;
  errBox.classList.add('hidden');
  const payment = { method };
  if (method === 'cash') payment.cash_received = v.cash;
  if (method === 'debt') { payment.debt_customer = v.name; payment.debt_phone = v.phone; }
  try {
    const r = await api.post('/kasir/sales', { client_ref: S.clientRef, member_id: S.member ? S.member.id : null, lines: cartLines(), payment, expected_total: S.priced.total });
    S.clientRef = '';
    const sale = r.sale;
    S.lines = []; S.member = null; S.priced = null; S.sel = -1;
    saveCart();
    closeDialog();
    renderAll();
    showLast('', '');
    beep('done');
    const printed = await printReceipt(r.receipt);
    showDone(sale, method, printed, r.price_changed);
  } catch (err) {
    finish.disabled = false;
    errBox.textContent = err.message;
    errBox.classList.remove('hidden');
    if (err.code === 'price_changed') reprice();
  }
}

export async function printReceipt(receipt) {
  if (!receipt) return true;
  // Ambil pengaturan meja terbaru (printer & lebar kertas bisa diubah admin kapan saja).
  try { S.station = await api.get('/kasir/station'); } catch (e) { /* pakai yang terakhir */ }
  const r = await printer.print(receipt, { printer: S.station.printer_name || '', paper_mm: S.station.paper_mm || 58 });
  if (r.ok) { S.lastReceipt = null; setPrinterPill(true, '', true); return true; }
  S.lastReceipt = receipt;
  setPrinterPill(false, r.error, true);
  showLast('warn', `Struk gagal dicetak. ${esc(r.error || '')}`, { label: 'Cetak ulang', fn: async () => {
    const ok = await printReceipt(S.lastReceipt);
    if (ok) { showLast('ok', 'Struk dicetak'); focusScan(); }
  } });
  return false;
}

function showDone(sale, method, printed, priceChanged) {
  const overlay = el('div.overlay', { id: 'done' });
  const change = sale.change_amount || 0;
  const extra = method === 'debt' ? '<div class="msg warn">Lembar pertama untuk pembeli, lembar kedua simpan di toko.</div>' : '';
  overlay.innerHTML = `<div class="dialog" style="text-align:center;width:640px">
    <div class="bigdone"><span class="ring">${icon('i-check')}</span><b style="font-size:var(--fs-lg)">Transaksi selesai${printed ? ' · Struk dicetak' : ''}</b></div>
    ${method === 'cash' ? `<div style="font-size:var(--fs-sm);letter-spacing:.14em;color:var(--ink-3);font-weight:700">KEMBALIAN</div>
    <div class="bigchange num">${rupiah(change)}</div>` : `<div style="font-size:var(--fs-xl);font-weight:700">${rupiah(sale.total)} · ${esc({ qris: 'QRIS', transfer: 'Transfer', debt: 'Utang' }[method] || '')}</div>`}
    ${extra}${priceChanged ? '<div class="msg warn">Harga sempat berubah saat transaksi; total di struk sudah memakai harga terbaru.</div>' : ''}
    ${printed ? '' : '<div class="msg warn">Struk gagal dicetak. Pakai tombol Cetak ulang di bawah kolom scan.</div>'}
    <div class="hint">Scan barang berikutnya untuk transaksi baru</div></div>`;
  document.body.appendChild(overlay);
  const big = overlay.querySelector('.bigchange');
  if (big) { // perkecil angka bila masih lebih lebar dari dialog
    let fs = parseFloat(getComputedStyle(big).fontSize);
    while (big.scrollWidth > big.clientWidth && fs > 32) { fs -= 4; big.style.fontSize = fs + 'px'; }
  }
  const close = () => { overlay.remove(); document.removeEventListener('keydown', onKey, true); focusScan(); };
  const onKey = (e) => {
    if (['Shift', 'Control', 'Alt'].indexOf(e.key) >= 0) return;
    close();
    if (e.key === 'Escape' || e.key === 'Enter') e.preventDefault();
  };
  setTimeout(() => document.addEventListener('keydown', onKey, true), 300);
  overlay.onclick = close;
}

// ---------------- Status server & printer ----------------
let timers = [];
let printFailed = false; // cetak terakhir gagal
function setPrinterPill(ok, why, fromPrint) {
  S.printerOk = ok;
  if (fromPrint) printFailed = !ok;
  else if (ok) printFailed = false;
  const p = $('#prn');
  if (!p) return;
  const fail = !ok && printFailed;
  p.classList.toggle('off', fail);
  p.classList.toggle('idle', !ok && !fail);
  p.title = ok ? 'Printer siap' : (why || 'Printer belum siap');
  p.textContent = ok ? 'Printer siap' : fail ? 'Cetak gagal' : 'Printer belum siap';
}
function startTimers() {
  timers.forEach(clearInterval);
  const beat = async () => {
    try { await api.post('/kasir/heartbeat'); } catch (e) { /* status online diatur api */ }
    const srv = $('#srv');
    if (srv) { srv.classList.toggle('off', !api.isOnline()); srv.textContent = api.isOnline() ? 'Server' : 'Server putus'; }
    updatePayState();
  };
  const prn = async () => {
    const s = await printer.status();
    setPrinterPill(s.ok, s.error);
  };
  beat(); prn();
  timers = [setInterval(beat, 15000), setInterval(prn, 30000)];
}

export function setShift(sh) { S.shift = sh; }
export { showOpenShift, renderAll };

start();
