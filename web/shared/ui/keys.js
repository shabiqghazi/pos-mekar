// Satu pengendali keyboard untuk seluruh aplikasi (10-frontend §4.1–4.3).
// - Fase capture di document; lapisan teratas (dialog terbuka terakhir) menerima tombol lebih dulu.
// - Ketikan yang jatuh di luar lapisan teratas dipindah ke kolom isian pertamanya pada event yang sama.
// - Ketikan saat lapisan sedang dibuka (data belum siap) ditampung lalu diteruskan.
// - Deteksi scanner: karakter dengan jeda < 30 ms diakhiri Enter.

const layers = []; // { el, onKey, scan, accept }
let buffer = null; // ketikan yang ditampung saat dialog sedang disiapkan
let last = 0;
let burst = '';
let burstFast = true;
const SCAN_GAP = 30;

export function pushLayer(layer) {
  layers.push(layer);
  return () => { const i = layers.indexOf(layer); if (i >= 0) layers.splice(i, 1); };
}
export function topLayer() { return layers[layers.length - 1] || null; }
export function hasLayer() { return layers.length > 0; }

// Mulai menampung ketikan (dipanggil sebelum await saat membuka dialog yang perlu data).
export function holdKeys() { buffer = ''; }
// Ambil tampungan dan berhenti menampung.
export function takeKeys() { const b = buffer || ''; buffer = null; return b; }

function firstInput(el) {
  return el && el.querySelector('input:not([type=checkbox]):not([type=radio]):not([type=hidden]):not([disabled]):not([readonly]), textarea:not([disabled])');
}

let rootHandler = null; // pengendali layar utama (kasir)
export function setRootHandler(fn) { rootHandler = fn; }

// Apakah rangkaian ketikan terakhir terlihat seperti hasil scanner.
export function lastWasScan() { return burstFast && burst.length >= 4; }

document.addEventListener('keydown', (e) => {
  const now = performance.now();
  if (e.key.length === 1) {
    burstFast = burst === '' ? true : burstFast && now - last < SCAN_GAP;
    burst += e.key;
  }
  const scanEnd = e.key === 'Enter' && burst.length >= 4 && burstFast && now - last < SCAN_GAP * 3;
  if (e.key === 'Enter' || e.key.length !== 1) { if (e.key !== 'Shift') { e.scanned = scanEnd; burst = ''; } }
  last = now;

  const printable = e.key.length === 1 && !e.ctrlKey && !e.altKey && !e.metaKey;
  if (buffer != null && printable) { e.preventDefault(); buffer += e.key; return; }

  const top = topLayer();
  if (top) {
    if (top.onKey && top.onKey(e) === true) { e.preventDefault(); return; }
    if (printable && top.el && !top.el.contains(document.activeElement)) {
      const inp = firstInput(top.el);
      if (inp) inp.focus();
    }
    return;
  }
  if (rootHandler) rootHandler(e);
}, true);
