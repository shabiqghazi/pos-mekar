// Format angka, uang, tanggal, dan satuan untuk tampilan (bahasa Indonesia).
export function num(n) {
  const v = Math.round(Number(n) || 0);
  const s = Math.abs(v).toString().replace(/\B(?=(\d{3})+(?!\d))/g, '.');
  return (v < 0 ? '-' : '') + s;
}

// rupiah(12500) -> "Rp12.500"; rupiah(-5000) -> "-Rp5.000"
export function rupiah(n) {
  const v = Math.round(Number(n) || 0);
  return (v < 0 ? '-Rp' : 'Rp') + num(Math.abs(v));
}

// parseMoney("Rp12.500") -> 12500 (titik/koma/spasi diabaikan). Kosong -> null.
export function parseMoney(s) {
  const d = String(s == null ? '' : s).replace(/[^\d]/g, '');
  return d === '' ? null : parseInt(d, 10);
}

// moneyInput: input uang dengan titik ribuan otomatis saat mengetik.
export function moneyInput(input) {
  input.classList.add('money');
  input.setAttribute('inputmode', 'numeric');
  input.setAttribute('autocomplete', 'off');
  input.addEventListener('input', () => {
    const v = parseMoney(input.value);
    const pos = input.value.length - input.selectionStart;
    input.value = v == null ? '' : num(v);
    const p = Math.max(0, input.value.length - pos);
    input.setSelectionRange(p, p);
  });
  return input;
}

const BULAN = ['Jan', 'Feb', 'Mar', 'Apr', 'Mei', 'Jun', 'Jul', 'Agu', 'Sep', 'Okt', 'Nov', 'Des'];
const BULAN_PANJANG = ['Januari', 'Februari', 'Maret', 'April', 'Mei', 'Juni', 'Juli', 'Agustus', 'September', 'Oktober', 'November', 'Desember'];
const HARI = ['Minggu', 'Senin', 'Selasa', 'Rabu', 'Kamis', 'Jumat', 'Sabtu'];

function parseTime(s) {
  if (s instanceof Date) return s;
  const m = /^(\d{4})-(\d{2})-(\d{2})(?:[ T](\d{2}):(\d{2})(?::(\d{2}))?)?/.exec(String(s || ''));
  if (!m) return null;
  return new Date(+m[1], +m[2] - 1, +m[3], +(m[4] || 0), +(m[5] || 0), +(m[6] || 0));
}

// "5 Des 2026"
export function dateShort(s) {
  const d = parseTime(s);
  return d ? `${d.getDate()} ${BULAN[d.getMonth()]} ${d.getFullYear()}` : '';
}
// "5 Des 2026 10.14"
export function dateTime(s) {
  const d = parseTime(s);
  return d ? `${dateShort(d)} ${clock(d)}` : '';
}
// "10.14"
export function clock(s) {
  const d = parseTime(s);
  return d ? String(d.getHours()).padStart(2, '0') + '.' + String(d.getMinutes()).padStart(2, '0') : '';
}
// "Sabtu 5 Des, 07.58"
export function dayLong(s) {
  const d = parseTime(s || new Date());
  return `${HARI[d.getDay()]} ${d.getDate()} ${BULAN[d.getMonth()]}, ${clock(d)}`;
}
export function monthName(m) { return BULAN_PANJANG[m]; }
export function isoDate(d) {
  return d.getFullYear() + '-' + String(d.getMonth() + 1).padStart(2, '0') + '-' + String(d.getDate()).padStart(2, '0');
}
export function daysSince(s) {
  const d = parseTime(s);
  if (!d) return 0;
  return Math.floor((Date.now() - d.getTime()) / 86400000);
}

// stockText(85, 'pcs', [{unit_name:'dus', factor:40}]) -> "2 dus 5 pcs"
export function stockText(qty, base, units) {
  const big = (units || []).filter((u) => u.factor > 1).sort((a, b) => b.factor - a.factor)[0];
  const q = Number(qty) || 0;
  if (!big || Math.abs(q) < big.factor) return num(q) + ' ' + base;
  const a = Math.abs(q);
  let s = num(Math.floor(a / big.factor)) + ' ' + big.unit_name;
  if (a % big.factor) s += ' ' + num(a % big.factor) + ' ' + base;
  return (q < 0 ? '-' : '') + s;
}

// unitLabel: "Dus isi 40" untuk satuan besar, "Pcs" untuk satuan dasar.
export function unitLabel(name, factor) {
  const n = String(name || '');
  const cap = n.charAt(0).toUpperCase() + n.slice(1);
  return factor > 1 ? `${cap} isi ${num(factor)}` : cap;
}

export function esc(s) {
  return String(s == null ? '' : s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

export const METHOD_LABEL = { cash: 'Tunai', qris: 'QRIS', transfer: 'Transfer', debt: 'Utang', exchange: 'Tukar' };
