// Pembungkus printer helper lokal (posmekar-printer.exe di 127.0.0.1:9123).
// Antarmuka: status(), print(receipt, opts), test(opts). Gagal cetak tidak
// membatalkan transaksi; pemanggil menampilkan pesan + Cetak ulang.
const BASE = 'http://127.0.0.1:9123';
let logoCache = { hash: '', b64: '' };
let knownHashes = [];

async function req(path, body, timeoutMs) {
  const ctl = new AbortController();
  const t = setTimeout(() => ctl.abort(), timeoutMs || 8000);
  try {
    const res = await fetch(BASE + path, {
      method: body ? 'POST' : 'GET',
      headers: body ? { 'Content-Type': 'application/json' } : {},
      body: body ? JSON.stringify(body) : undefined,
      signal: ctl.signal,
    });
    const data = await res.json().catch(() => ({}));
    return { ok: res.ok && data.ok !== false, status: res.status, data };
  } catch (e) {
    return { ok: false, status: 0, data: { error: 'Program printer (POS Mekar Printer) tidak berjalan di komputer ini' } };
  } finally {
    clearTimeout(t);
  }
}

export async function status() {
  const r = await req('/status', null, 3000);
  if (r.ok) knownHashes = r.data.logo_hashes || [];
  return r.ok ? { ok: true, printers: r.data.printers || [], default: r.data.default || '', simulator: r.data.simulator || '', preview: r.data.preview || '' } : { ok: false, error: r.data.error };
}

async function logoB64(hash) {
  if (logoCache.hash === hash) return logoCache.b64;
  const res = await fetch('/api/public/logo?h=' + encodeURIComponent(hash));
  if (!res.ok) return '';
  const buf = new Uint8Array(await res.arrayBuffer());
  let bin = '';
  for (let i = 0; i < buf.length; i += 8192) bin += String.fromCharCode.apply(null, buf.subarray(i, i + 8192));
  logoCache = { hash, b64: btoa(bin) };
  return logoCache.b64;
}

// print mengirim JSON struk. opts: {printer, paper_mm}. Hasil: {ok, error?}
export async function print(receipt, opts) {
  const body = { printer: (opts && opts.printer) || '', paper_mm: (opts && opts.paper_mm) || 58, receipt };
  const hash = receipt && receipt.store && receipt.store.logo_hash;
  if (hash && knownHashes.indexOf(hash) < 0) body.logo_png_base64 = await logoB64(hash);
  let r = await req('/print', body, 15000);
  if (!r.ok && r.data && r.data.code === 'need_logo' && hash) {
    body.logo_png_base64 = await logoB64(hash);
    r = await req('/print', body, 15000);
  }
  if (r.ok && hash) knownHashes = [hash];
  return r.ok ? { ok: true } : { ok: false, error: (r.data && r.data.error) || 'Struk gagal dicetak' };
}

export async function test(opts) {
  const r = await req('/test', { printer: (opts && opts.printer) || '', paper_mm: (opts && opts.paper_mm) || 58 }, 15000);
  return r.ok ? { ok: true } : { ok: false, error: (r.data && r.data.error) || 'Cetak uji gagal' };
}
