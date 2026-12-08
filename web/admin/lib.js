// Alat bersama halaman admin: API, sesi, alamat, format periode.
import { createApi } from '../shared/api.js';
import { rupiah, num } from '../shared/format.js';

export const api = createApi('admin');
export const S = { user: null, info: null };

export function can(p) { return !!(S.user && S.user.permissions.indexOf(p) >= 0); }
export function go(hash) { if (location.hash === hash) window.dispatchEvent(new HashChangeEvent('hashchange')); else location.hash = hash; }

// Jumlah stok sebagai teks: "120 pcs (5 dus + 0)".
export function stockText(qty, base, bigFactor, bigUnit) {
  let s = num(qty) + ' ' + (base || '');
  if (bigFactor > 1 && Math.abs(qty) >= bigFactor) {
    const big = Math.trunc(qty / bigFactor);
    const rest = qty - big * bigFactor;
    s += ` (${num(big)} ${bigUnit}${rest ? ' + ' + num(rest) : ''})`;
  }
  return s;
}
export function costText(c) { return c == null ? '-' : rupiah(Math.round(c / 100)); }

// ---- Periode (Harian/Mingguan/Bulanan/Tahunan + ◀ ▶), sama dengan laporan ----
const BULAN = ['Januari', 'Februari', 'Maret', 'April', 'Mei', 'Juni', 'Juli', 'Agustus', 'September', 'Oktober', 'November', 'Desember'];
const pad = (n) => String(n).padStart(2, '0');
export function iso(d) { return d.getFullYear() + '-' + pad(d.getMonth() + 1) + '-' + pad(d.getDate()); }
function parseIso(s) { const [y, m, d] = s.split('-').map(Number); return new Date(y, m - 1, d); }

// periodRange menghitung {from,to,label} dari jenis periode dan tanggal acuan.
export function periodRange(period, date) {
  const d = parseIso(date);
  let from = new Date(d);
  let to = new Date(d);
  let label = '';
  if (period === 'week') {
    const dow = (d.getDay() + 6) % 7; // Senin = 0
    from.setDate(d.getDate() - dow);
    to = new Date(from); to.setDate(from.getDate() + 6);
    label = `${from.getDate()} ${BULAN[from.getMonth()].slice(0, 3)} – ${to.getDate()} ${BULAN[to.getMonth()].slice(0, 3)} ${to.getFullYear()}`;
  } else if (period === 'month') {
    from = new Date(d.getFullYear(), d.getMonth(), 1);
    to = new Date(d.getFullYear(), d.getMonth() + 1, 0);
    label = BULAN[d.getMonth()] + ' ' + d.getFullYear();
  } else if (period === 'year') {
    from = new Date(d.getFullYear(), 0, 1);
    to = new Date(d.getFullYear(), 11, 31);
    label = 'Tahun ' + d.getFullYear();
  } else {
    label = d.toLocaleDateString('id-ID', { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' });
  }
  return { from: iso(from), to: iso(to), label };
}

// Cari dari kotak cari global (gaya TailAdmin): dibaca sekali oleh halaman tujuan.
export function takeGlobalQ() {
  try { const v = sessionStorage.getItem('posmekar.admin.gq') || ''; sessionStorage.removeItem('posmekar.admin.gq'); return v; } catch (e) { return ''; }
}

// Keadaan daftar di alamat (?pq=..&pf=..): muat ulang menjaga pencarian/filter/halaman. Tidak menambah riwayat.
export function urlGet(k) { try { return new URL(location.href).searchParams.get(k); } catch (e) { return null; } }
export function urlSet(obj) {
  try {
    const u = new URL(location.href);
    Object.keys(obj).forEach((k) => { if (obj[k] === '' || obj[k] == null) u.searchParams.delete(k); else u.searchParams.set(k, String(obj[k])); });
    history.replaceState(null, '', u.toString());
  } catch (e) { /* abaikan */ }
}
