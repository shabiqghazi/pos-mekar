// State kasir + logika keranjang (tanpa tampilan). Komponen memakai useStore() untuk ikut
// digambar ulang setiap kali state berubah. API server tidak berubah (03-api.md §3).
import { useLayoutEffect, useState } from 'preact/hooks';
import { createApi } from '../shared/api.js';
import { beep } from '../shared/sound.js';
import * as printer from '../shared/printer.js';

export const api = createApi('kasir');

export const S = {
  info: null,        // /public/info
  user: null,        // sesi
  shift: null,
  station: null,     // /kasir/station
  screen: 'loading', // loading | error | login | shift | pos
  loginMsg: '',
  lines: [],         // {key, unit_id, qty, open_total?, open_base_qty?, name, unit_name, factor, open, price?, kind?}
  priced: null,      // hasil /cart/price
  priceError: '',
  sel: -1,
  member: null,
  qtyFirst: 0,
  flashKey: 0,       // baris yang baru ditambah (kilat)
  pulseKey: 0,       // baris yang jumlahnya bertambah (denyut)
  pulseSeq: 0,
  last: null,        // pita di bawah kolom scan {kind, text, action:{label, fn}, seq}
  dialogs: [],       // tumpukan dialog {id, C, props}
  done: null,        // layar transaksi selesai
  online: true,
  printer: 'idle',   // ok | idle | fail
  printerWhy: '',
  lastReceipt: null,
  clientRef: '',
};

// ---------- langganan ----------
const subs = new Set();
let queued = false;
let ver = 0; // naik setiap emit, supaya komponen yang baru berlangganan tidak ketinggalan
export function emit() {
  ver++;
  if (queued) return;
  queued = true;
  Promise.resolve().then(() => { queued = false; subs.forEach((f) => f()); });
}
export function useStore() {
  const [, set] = useState(0);
  const seen = ver;
  useLayoutEffect(() => {
    const f = () => set((x) => x + 1);
    subs.add(f);
    if (ver !== seen) f(); // ada perubahan antara render dan berlangganan
    return () => subs.delete(f);
  }, []);
  return S;
}

export const can = (p) => !!(S.user && S.user.permissions.indexOf(p) >= 0);

// ---------- dialog ----------
let dlgSeq = 0;
// openDialog(Komponen, props): tampil di render berikutnya (microtask), sebelum ketikan berikutnya.
export function openDialog(C, props) {
  const scan = document.getElementById('scan');
  if (scan) { scan.value = ''; } // sisa ketikan tidak boleh terbaca sebagai barcode
  const id = ++dlgSeq;
  S.dialogs = S.dialogs.concat([{ id, C, props: props || {} }]);
  emit();
  return id;
}
export function closeDialog(id) {
  S.dialogs = id == null ? S.dialogs.slice(0, -1) : S.dialogs.filter((d) => d.id !== id);
  emit();
  if (!S.dialogs.length) focusScan();
}
export function closeAll() { S.dialogs = []; emit(); }

export function focusScan() {
  setTimeout(() => {
    if (S.dialogs.length || S.done) return;
    const s = document.getElementById('scan');
    if (s && document.activeElement !== s) s.focus();
  }, 0);
}

// ---------- pita pesan ----------
let lastSeq = 0;
let lastTimer = null;
export function showLast(kind, text, action, ms) {
  clearTimeout(lastTimer);
  S.last = text ? { kind, text, action, seq: ++lastSeq } : null;
  if (text && ms) { const my = lastSeq; lastTimer = setTimeout(() => { if (S.last && S.last.seq === my) { S.last = null; emit(); } }, ms); }
  emit();
}

// ---------- penyimpanan keranjang ----------
let keySeq = 0;
const cartKey = () => 'posmekar.kasir.cart.' + (S.user ? S.user.user_id : '');
export function saveCart() {
  try { sessionStorage.setItem(cartKey(), JSON.stringify({ lines: S.lines, member: S.member })); } catch (e) { /* abaikan */ }
}
export function loadCart() {
  try {
    const c = JSON.parse(sessionStorage.getItem(cartKey()) || 'null');
    if (c) { S.lines = c.lines || []; S.member = c.member || null; keySeq = S.lines.reduce((a, l) => Math.max(a, l.key || 0), 0); }
  } catch (e) { /* abaikan */ }
}
export function clearCart() {
  S.lines = []; S.member = null; S.priced = null; S.sel = -1; S.priceError = '';
  saveCart();
  emit();
}
export function stationCode() { try { return localStorage.getItem('posmekar.kasir.station') || ''; } catch (e) { return ''; } }
export function saveStationCode(c) { try { localStorage.setItem('posmekar.kasir.station', c); } catch (e) { /* abaikan */ } }

// ---------- harga ----------
let priceTimer = null;
let priceSeq = 0;
export function changed() {
  saveCart();
  emit();
  clearTimeout(priceTimer);
  priceTimer = setTimeout(reprice, 150);
}
export async function reprice() {
  const seq = ++priceSeq;
  if (!S.lines.length) { S.priced = null; S.priceError = ''; emit(); return; }
  try {
    const r = await api.post('/kasir/cart/price', { member_id: S.member ? S.member.id : null, lines: cartLines() });
    if (seq !== priceSeq) return;
    S.priced = r;
    S.priceError = '';
  } catch (err) {
    if (seq !== priceSeq) return;
    S.priced = null;
    S.priceError = err.message;
    if (err.status !== 0) { beep('error'); showLast('err', err.message); }
  }
  emit();
}
export function cartLines() {
  return S.lines.map((l) => {
    if (!l.open) return { unit_id: l.unit_id, qty: l.qty };
    return l.open_base_qty ? { unit_id: l.unit_id, open_base_qty: l.open_base_qty } : { unit_id: l.unit_id, open_total: l.open_total };
  });
}
// Hasil hitung masih sesuai isi keranjang (syarat tombol Bayar).
export function pricedFresh() {
  const p = S.priced;
  if (!p || !p.lines || p.lines.length !== S.lines.length) return false;
  return S.lines.every((l, i) => p.lines[i].unit_id === l.unit_id && (l.open || p.lines[i].qty === l.qty));
}

// Hasil hitung baris i hanya dipakai bila keranjang tidak berubah sejak dihitung.
export function pricedLine(i) {
  const p = S.priced && S.priced.lines[i];
  const l = S.lines[i];
  return p && l && p.unit_id === l.unit_id ? p : null;
}

// ---------- menambah barang ----------
export function setQtyFirst(n) { S.qtyFirst = n; emit(); }

export function newKey() { return ++keySeq; }

// u: {unit_id, name, unit_name, factor, open, price, kind, active}
export function addUnit(u, qty, onOpen) {
  if (u.active === false || u.active === 0) {
    beep('error');
    showLast('err', `${u.name} sudah tidak dijual. Panggil Supervisi.`);
    return;
  }
  if (u.open) { if (onOpen) onOpen(u, qty); return; }
  const i = S.lines.findIndex((l) => l.unit_id === u.unit_id && !l.open);
  if (i >= 0) {
    S.lines[i].qty += qty;
    S.sel = i;
    S.pulseKey = S.lines[i].key; S.pulseSeq++;
  } else {
    S.lines.push({ key: newKey(), unit_id: u.unit_id, qty, name: u.name, unit_name: u.unit_name, factor: u.factor, open: false, kind: u.kind, price: u.price });
    S.sel = S.lines.length - 1;
    S.flashKey = S.lines[S.sel].key;
  }
  showLast('ok', `${u.name}${u.factor > 1 ? ' · ' + u.unit_name : ''}${qty > 1 ? ' × ' + qty : ''}`, null, 0);
  S.last.price = u.price;
  changed();
}

export function addBundle(b, sets) {
  if (!b.active) { beep('error'); showLast('err', `Paket ${b.name} tidak aktif.`); return; }
  for (const it of b.items) {
    const i = S.lines.findIndex((l) => l.unit_id === it.unit_id && !l.open);
    if (i >= 0) S.lines[i].qty += it.qty * sets;
    else S.lines.push({ key: newKey(), unit_id: it.unit_id, qty: it.qty * sets, name: it.name, unit_name: it.unit_name, factor: it.factor, open: false });
  }
  S.sel = S.lines.length - 1;
  S.flashKey = S.lines[S.sel].key;
  showLast('ok', `PAKET ${b.name}${sets > 1 ? ' × ' + sets : ''}`);
  S.last.price = b.price * sets;
  changed();
}

export function deleteSelected() {
  if (S.sel < 0 || !S.lines[S.sel]) { showLast('warn', 'Pilih barang di keranjang dulu (↑ ↓).', null, 4000); return; }
  const at = S.sel;
  const removed = S.lines.splice(at, 1)[0];
  S.sel = Math.min(at, S.lines.length - 1);
  changed();
  showLast('warn', `${removed.name} dihapus dari keranjang.`, { label: 'Urungkan', fn: () => {
    S.lines.splice(at, 0, removed);
    S.sel = at;
    S.flashKey = removed.key;
    showLast('', '');
    changed();
    focusScan();
  } }, 5000);
}

// Saran promo beli X gratis Y: tambah jumlahnya.
export function addHintQty(i) {
  const l = S.lines[i];
  const p = pricedLine(i);
  const h = p && p.promo_hint;
  if (!l || !h || l.open) return false;
  l.qty += h.add_qty;
  S.sel = i;
  S.pulseKey = l.key; S.pulseSeq++;
  showLast('ok', `${l.name} + ${h.add_qty}${h.free ? ' (gratis)' : ''}`);
  changed();
  focusScan();
  return true;
}

// ---------- pembulatan tunai (SA 13 A): ke atas ke satuan pengaturan, hanya untuk uang tunai ----------
export const cashRounding = (x) => {
  const u = S.station && S.station.cash_round_unit != null ? S.station.cash_round_unit : 0;
  return u > 1 && x > 0 && x % u ? u - (x % u) : 0;
};
export const cashDue = (x) => x + cashRounding(x);
// Donasi Rp1–99 (SA 14): selisih ke kelipatan Rp100 berikutnya; 0 bila total sudah kelipatan Rp100.
export const donationFor = (x) => (x > 0 && x % 100 ? 100 - (x % 100) : 0);

// ---------- cetak ----------
export async function printReceipt(receipt) {
  if (!receipt) return true;
  try { S.station = await api.get('/kasir/station'); } catch (e) { /* pakai yang terakhir */ }
  const r = await printer.print(receipt, { printer: S.station.printer_name || '', paper_mm: S.station.paper_mm || 58 });
  if (r.ok) { S.lastReceipt = null; S.printer = 'ok'; emit(); return true; }
  S.lastReceipt = receipt;
  S.printer = 'fail';
  S.printerWhy = r.error || '';
  const done = S.last && S.last.kind === 'ok' && S.last.text ? S.last.text + ' · ' : '';
  showLast('warn', `${done}Struk gagal dicetak. ${r.error || ''}`, { label: 'Cetak ulang', fn: async () => {
    const ok = await printReceipt(S.lastReceipt);
    if (ok) { showLast('ok', 'Struk dicetak', null, 3000); focusScan(); }
  } });
  return false;
}

export async function checkPrinter() {
  const s = await printer.status();
  if (s.ok) { S.printer = 'ok'; S.printerWhy = ''; }
  else if (S.printer !== 'fail') { S.printer = 'idle'; S.printerWhy = s.error || ''; }
  emit();
}

export function newClientRef() {
  return Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 10) + '-' + (S.user ? S.user.station_code : '');
}

// Teks "PPN 11%".
export function vatText(p) {
  const r = p.vat_rate_bp || 0;
  return `${p.vat_label || 'PPN'} ${String(r / 100).replace('.', ',')}%`;
}

// Barang harga diisi kasir: teks jumlah dalam satuan jual (mis. "0,25 kg").
export function openQtyText(base, factor, unit) {
  const f = factor || 1;
  const v = Math.round((base / f) * 1000) / 1000;
  return String(v).replace('.', ',') + (unit ? ' ' + unit : '');
}

api.on('offline', () => { S.online = false; emit(); });
api.on('online', () => { S.online = true; emit(); });
