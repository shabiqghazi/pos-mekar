// Dialog kasir: F2 Cari barang, F4 Jumlah & satuan, harga diisi kasir, F8 Member, F9 Bayar.
import { html } from '../shared/html.js';
import { useEffect, useRef, useState } from 'preact/hooks';
import { Dialog, Button, Icon, Badge, MoneyInput, Spinner } from '../shared/ui/index.js';
import { num, rupiah, unitLabel, parseMoney } from '../shared/format.js';
import { beep } from '../shared/sound.js';
import {
  S, api, emit, can, closeDialog, openDialog, showLast, changed, reprice, addUnit, addBundle, newKey, cartLines,
  printReceipt, newClientRef, vatText, openQtyText, saveCart, focusScan, donationFor,
} from './store.js';
import { openOpenPrice } from './app.js';

// ---------------- F2 Cari barang ----------------
export function SearchDialog({ dlgId }) {
  const [q, setQ] = useState('');
  const [items, setItems] = useState([]);
  const [sel, setSel] = useState(0);
  const [loading, setLoading] = useState(false);
  const list = useRef();
  useEffect(() => {
    const v = q.trim();
    if (v.length < 2) { setItems([]); return undefined; }
    const t = setTimeout(async () => {
      setLoading(true);
      try { setItems(await api.get('/kasir/products?q=' + encodeURIComponent(v))); } catch (e) { setItems([]); }
      setSel(0); setLoading(false);
    }, 150);
    return () => clearTimeout(t);
  }, [q]);
  useEffect(() => { const s = list.current && list.current.querySelector('.sel'); if (s) s.scrollIntoView({ block: 'nearest' }); }, [sel, items]);
  const pick = async (i) => {
    const it = items[i];
    if (!it) return;
    const qty = S.qtyFirst || 1;
    S.qtyFirst = 0;
    closeDialog(dlgId);
    try {
      if (it.type === 'bundle') addBundle((await api.get('/kasir/bundles/' + it.bundle_id)).bundle, qty);
      else addUnit(await api.get('/kasir/units/' + it.unit_id), qty, openOpenPrice);
    } catch (e) { beep('error'); showLast('err', 'Barang gagal ditambahkan: ' + e.message); }
  };
  const onKey = (e) => {
    if (e.key === 'ArrowDown') { setSel((s) => Math.min(items.length - 1, s + 1)); return true; }
    if (e.key === 'ArrowUp') { setSel((s) => Math.max(0, s - 1)); return true; }
    if (e.key === 'Enter') { pick(sel); return true; }
    return false;
  };
  return html`<${Dialog} title="Cari Barang" width=${640} onClose=${() => closeDialog(dlgId)} onKey=${onKey} class="overlay">
    <div class="relative"><span class="pointer-events-none absolute left-4 top-0 flex h-ctl-lg items-center text-ink-3"><${Icon} name="i-search" /></span>
      <input name="q" class="input input-lg pl-12" placeholder="Ketik nama barang (minimal 2 huruf)" autocomplete="off" data-noenter="1" value=${q} onInput=${(e) => setQ(e.target.value)} />
      ${loading && html`<span class="absolute right-4 top-0 flex h-ctl-lg items-center text-ink-3"><${Spinner} /></span>`}</div>
    <div ref=${list} id="sres" class="list grid max-h-[52vh] gap-1 overflow-auto">
      ${items.map((it, i) => html`<div key=${i} data-i=${i} onClick=${() => pick(i)} onMouseMove=${() => i !== sel && setSel(i)}
        class=${'it flex min-h-ctl cursor-pointer items-center justify-between gap-3 rounded px-4 py-2 transition-colors duration-fast ' + (i === sel ? 'sel bg-select' : '')}>
        <span>${it.type === 'bundle' ? html`<${Badge} kind="promo">PAKET<//> <b>${it.name}</b>` : html`<b>${it.name}</b> · ${unitLabel(it.unit_name, it.factor)}
          ${it.open && html` <${Badge} kind="warn">HARGA DIISI<//>`}${it.kind === 'recipe' && html` <${Badge}>RACIKAN<//>`}${it.kind === 'coin' && html` <${Badge}>KOIN<//>`}`}</span>
        <span class="font-bold">${rupiah(it.price)}</span></div>`)}
      ${!items.length && q.trim().length >= 2 && !loading && html`<div class="px-4 py-2 text-ink-3">Tidak ada barang dengan nama itu.</div>`}
    </div>
    <div class="text-sm text-ink-2">↑ ↓ pilih · Enter tambahkan · Esc batal</div>
  <//>`;
}

// ---------------- F4 Ubah jumlah & satuan ----------------
export function EditDialog({ dlgId, index }) {
  const line = S.lines[index];
  const [units, setUnits] = useState(null);
  const [unitId, setUnitId] = useState(line.unit_id);
  const [qty, setQty] = useState(String(line.qty));
  const [err, setErr] = useState('');
  const qIn = useRef();
  useEffect(() => {
    api.get('/kasir/units/' + line.unit_id).then((r) => setUnits(r.units || [])).catch((e) => setErr(e.message));
  }, []);
  const q = parseInt(qty, 10) || 0;
  const u = (units || []).find((x) => x.unit_id === unitId) || { price: line.price || 0 };
  const save = () => {
    if (!units) return;
    if (q <= 0) {
      S.lines.splice(index, 1);
      S.sel = Math.min(index, S.lines.length - 1);
    } else {
      const other = S.lines.findIndex((l, i) => i !== index && l.unit_id === unitId && !l.open);
      if (other >= 0) {
        S.lines[other].qty += q;
        S.lines.splice(index, 1);
        S.sel = other > index ? other - 1 : other;
      } else {
        Object.assign(line, { unit_id: unitId, qty: q, unit_name: u.unit_name, factor: u.factor, price: u.price });
      }
    }
    closeDialog(dlgId);
    changed();
  };
  const step = (n) => { setQty(String(Math.max(0, q + n))); qIn.current.focus(); };
  const onKey = (e) => {
    if (!units) return false;
    if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
      const i = units.findIndex((x) => x.unit_id === unitId);
      const n = units[Math.max(0, Math.min(units.length - 1, i + (e.key === 'ArrowLeft' ? -1 : 1)))];
      if (n) setUnitId(n.unit_id);
      return true;
    }
    if (e.key === 'ArrowUp') { step(1); return true; }
    if (e.key === 'ArrowDown') { step(-1); return true; }
    return false;
  };
  return html`<${Dialog} title=${line.name} width=${560} onClose=${() => closeDialog(dlgId)} onKey=${onKey} initialFocus=${qIn} class="overlay"
    actions=${html`<${Button} variant="primary" size="lg" data-primary id="eok" disabled=${!units} onClick=${save}>SIMPAN <kbd>Enter</kbd><//>`}>
    <div class="text-sm text-ink-2">Satuan (← → untuk pindah)</div>
    <div id="eunits" class="grid grid-cols-3 gap-2">
      ${units ? units.map((x) => html`<button type="button" class=${'btn min-h-14 flex-col gap-1 rounded ' + (x.unit_id === unitId ? 'on' : '')} data-u=${x.unit_id}
          onClick=${() => { setUnitId(x.unit_id); qIn.current.focus(); }}>${unitLabel(x.unit_name, x.factor)}<span class="text-sm font-normal text-ink-2">${rupiah(x.price)}</span></button>`)
        : html`<div class="col-span-3 flex items-center gap-2 text-ink-3"><${Spinner} /> Memuat satuan…</div>`}
    </div>
    <div class="text-sm text-ink-2">Jumlah</div>
    <div class="flex items-center justify-center gap-2">
      <button type="button" class="btn h-ctl-lg w-[52px] px-0 text-xl" id="eminus" onClick=${() => step(-1)}>−</button>
      <input ref=${qIn} id="eqty" class="input h-ctl-lg w-[120px] text-center text-xl font-bold" inputmode="numeric" autocomplete="off" value=${qty}
        onInput=${(e) => { const v = e.target.value.replace(/\D/g, ''); e.target.value = v; setQty(v); }} />
      <button type="button" class="btn h-ctl-lg w-[52px] px-0 text-xl" id="eplus" onClick=${() => step(1)}>+</button>
    </div>
    <div class="flex items-baseline justify-between"><span>Subtotal</span><b id="esub" class="text-lg">${rupiah((u.price || 0) * q)}</b></div>
    ${q <= 0 && html`<div class="msg msg-warn" id="ezero">Barang akan dihapus dari keranjang</div>`}
    ${err && html`<div class="msg msg-err">${err}</div>`}
  <//>`;
}

// ---------------- Barang harga diisi kasir ----------------
function parseWeight(s) {
  const t = String(s || '').replace(/[^\d.,]/g, '').replace(/\./g, '').replace(',', '.');
  const v = parseFloat(t);
  return isFinite(v) ? v : 0;
}
export function OpenPriceDialog({ dlgId, u, qty, editIndex }) {
  const line = editIndex != null ? S.lines[editIndex] : null;
  const f = u.factor || 1;
  const price = u.price || 0;
  const init = () => {
    if (line) return line.open_base_qty ? { mode: 'qty', w: openQtyText(line.open_base_qty, f, '') } : { mode: 'total', t: line.open_total };
    if (qty > 1) return { mode: 'qty', w: String(qty) };
    return { mode: 'total', t: null };
  };
  const [st, setSt] = useState(() => {
    const s = init();
    if (s.mode === 'qty') { const base = Math.round(parseWeight(s.w) * f); s.t = base && price ? Math.round(base * price / f) : null; }
    else s.w = s.t && price ? openQtyText(Math.round(s.t * f / price), f, '') : '';
    return s;
  });
  const [err, setErr] = useState('');
  const wRef = useRef(); const tRef = useRef();
  const onTotal = (v) => setSt({ mode: 'total', t: v, w: v && price ? openQtyText(Math.round(v * f / price), f, '') : '' });
  const onWeight = (s) => { const base = Math.round(parseWeight(s) * f); setSt({ mode: 'qty', w: s, t: base && price ? Math.round(base * price / f) : null }); };
  const ok = () => {
    let data;
    const fail = (m, r) => { setErr(m); beep('error'); r.current.focus(); };
    if (st.mode === 'total') {
      if (!st.t) return fail('Total harga harus diisi', tRef);
      if (Math.round(st.t * f / price) < 1) return fail('Jumlah terlalu kecil', tRef);
      data = { open_total: st.t, open_base_qty: 0 };
    } else {
      const base = Math.round(parseWeight(st.w) * f);
      if (!base) return fail('Berat / jumlah harus diisi', wRef);
      if (Math.round(base * price / f) < 1) return fail('Jumlah terlalu kecil', wRef);
      data = { open_base_qty: base, open_total: 0 };
    }
    if (line) Object.assign(line, data);
    else {
      S.lines.push(Object.assign({ key: newKey(), unit_id: u.unit_id, name: u.name, unit_name: u.unit_name, factor: f, open: true, price }, data));
      S.sel = S.lines.length - 1;
      S.flashKey = S.lines[S.sel].key;
      const tot = data.open_total || Math.round(data.open_base_qty * price / f);
      const base = data.open_base_qty || Math.round(data.open_total * f / price);
      showLast('ok', `${u.name} · ${openQtyText(base, f, u.unit_name)}`);
      S.last.price = tot;
    }
    closeDialog(dlgId);
    changed();
  };
  const calc = 'bg-canvas text-ink-2';
  return html`<${Dialog} title=${html`${u.name} <span class="text-base font-semibold text-ink-2">${rupiah(price)} / ${u.unit_name}</span>`} width=${600}
    onClose=${() => closeDialog(dlgId)} initialFocus=${st.mode === 'qty' ? wRef : tRef} class="overlay"
    actions=${html`<${Button} onClick=${() => closeDialog(dlgId)}>Batal<//><${Button} variant="primary" data-primary id="ook" onClick=${ok}>${line ? 'SIMPAN' : 'TAMBAHKAN'} <kbd>Enter</kbd><//>`}>
    <div class="text-sm text-ink-2">Ketik salah satu, yang lain terisi sendiri</div>
    <div class="grid grid-cols-[1fr_auto_1fr] items-end gap-3">
      <label class="field"><span>Berat / jumlah (${u.unit_name})</span><input ref=${wRef} name="w" class=${'input input-lg text-right text-xl font-bold ' + (st.mode === 'total' ? calc : '')} inputmode="decimal" autocomplete="off" value=${st.w} onInput=${(e) => onWeight(e.target.value)} /></label>
      <span class="flex h-ctl-lg items-center text-xl text-ink-3">⇄</span>
      <label class="field"><span>Total harga</span><${MoneyInput} inputRef=${tRef} name="total" size="lg" class=${'text-xl font-bold ' + (st.mode !== 'total' ? calc : '')} value=${st.t} onValue=${onTotal} /></label>
    </div>
    ${err && html`<div class="msg msg-err" id="operr">${err}</div>`}
  <//>`;
}

// ---------------- F8 Member ----------------
export function MemberDialog({ dlgId }) {
  const [phone, setPhone] = useState('');
  const [found, setFound] = useState(null);
  const [res, setRes] = useState(null); // {kind, text}
  const [busy, setBusy] = useState(false);
  const use = () => { S.member = found; closeDialog(dlgId); changed(); };
  const find = async () => {
    const v = phone.trim();
    if (!v) return;
    setBusy(true);
    try {
      const m = await api.get('/kasir/members/by-phone/' + encodeURIComponent(v));
      // Satu Enter: ketemu langsung dipakai (nama member ditampilkan di keranjang dan pesan).
      S.member = m; closeDialog(dlgId); changed(); showLast('ok', `Member ${m.name} dipakai`, null, 3500);
      return;
    } catch (err) {
      setRes(err.status === 404 ? { kind: 'warn', text: `Nomor ${v} belum terdaftar.`, notFound: true } : { kind: 'err', text: err.message });
    }
    setBusy(false);
  };
  const actions = found ? html`<${Button} variant="primary" data-primary id="muse" onClick=${use}>PAKAI MEMBER INI <kbd>Enter</kbd><//>`
    : res && res.notFound ? (can('member.create') ? html`<${Button} id="mnew" onClick=${() => { closeDialog(dlgId); openDialog(RegisterMemberDialog, { phone: phone.trim() }); }}>Daftarkan member baru<//>` : null)
      : html`<${Button} variant="primary" data-primary id="mfind" disabled=${busy} onClick=${find}>CARI <kbd>Enter</kbd><//>`;
  return html`<${Dialog} title="Member" onClose=${() => closeDialog(dlgId)} actions=${actions} class="overlay">
    <label class="field"><span>Nomor HP member</span><input name="phone" inputmode="tel" class="input input-lg" autocomplete="off" value=${phone}
      onInput=${(e) => { setPhone(e.target.value); setFound(null); setRes(null); }} /></label>
    ${res && html`<div class=${'msg motion-safe:animate-fade-in ' + (res.kind === 'ok' ? 'msg-ok' : res.kind === 'warn' ? 'msg-warn' : 'msg-err')}>${res.text}</div>`}
  <//>`;
}

function RegisterMemberDialog({ dlgId, phone }) {
  const [name, setName] = useState('');
  const [ph, setPh] = useState(phone);
  const [err, setErr] = useState('');
  const go = async () => {
    try {
      const m = await api.post('/kasir/members', { name: name.trim(), phone: ph.trim() });
      S.member = { id: m.id, name: m.name, phone: m.phone };
      closeDialog(dlgId);
      showLast('ok', 'Member ' + m.name + ' terdaftar', null, 4000);
      changed();
    } catch (e) { setErr(e.message); }
  };
  return html`<${Dialog} title="Daftar member baru" onClose=${() => closeDialog(dlgId)} class="overlay"
    actions=${html`<${Button} variant="primary" data-primary id="rok" onClick=${go}>DAFTARKAN & PAKAI <kbd>Enter</kbd><//>`}>
    <label class="field"><span>Nama</span><input name="name" class="input input-lg" value=${name} onInput=${(e) => setName(e.target.value)} /></label>
    <label class="field"><span>Nomor HP</span><input name="phone" class="input input-lg" value=${ph} onInput=${(e) => setPh(e.target.value)} /></label>
    ${err && html`<div class="msg msg-err">${err}</div>`}<//>`;
}

// ---------------- Kotak kembalian (dipakai Bayar, pelunasan, tukar) ----------------
// Netral sebelum ada ketikan; merah hanya bila sudah diketik dan kurang (ulasan UX #2).
export function ChangeBox({ cash, total }) {
  const empty = cash == null;
  const diff = (cash || 0) - total;
  const cls = empty ? 'idle bg-canvas text-ink-3' : diff < 0 ? 'short bg-danger-soft text-danger' : 'bg-success-soft text-success-ink';
  return html`<div class=${'change flex min-h-ctl-lg items-center justify-between rounded px-4 py-2 transition-colors duration-fast ' + cls}>
    <span class=${empty ? 'font-semibold' : 'text-lg font-bold'}>${empty ? 'Ketik uang yang diterima' : diff < 0 ? 'UANG KURANG' : 'KEMBALIAN'}</span>
    ${!empty && html`<b class="text-[32px] leading-none">${rupiah(Math.abs(diff))}</b>`}</div>`;
}

export function quickAmounts(total) {
  const out = [];
  for (const step of [5000, 10000, 20000, 50000, 100000]) {
    const v = Math.ceil(total / step) * step;
    if (v > total && out.indexOf(v) < 0) out.push(v);
    if (out.length >= 3) break;
  }
  return out;
}

const METHODS = [['cash', 'i-cash', 'TUNAI', '1'], ['qris', 'i-qr', 'QRIS', '2'], ['transfer', 'i-bank', 'TRANSFER', '3'], ['debt', 'i-note', 'UTANG', '4']];
export function MethodButtons({ value, onChange, only }) {
  const list = METHODS.filter((m) => !only || only.indexOf(m[0]) >= 0);
  return html`<div id="methods" class=${'methods grid gap-2 ' + (list.length === 4 ? 'grid-cols-4' : 'grid-cols-3')}>
    ${list.map(([m, ic, label, k]) => html`<button type="button" data-m=${m} title=${'Alt+' + k + ' (atau ' + k + ' di luar kolom isian)'} onClick=${() => onChange(m)}
      class=${'btn min-h-act flex-col gap-1 rounded text-sm ' + (value === m ? 'on border-2' : '')}><${Icon} name=${ic} size=${22} />${label} <kbd>${k}</kbd></button>`)}</div>`;
}

// ---------------- F9 Bayar ----------------
export function PayDialog({ dlgId }) {
  const pp = S.priced;
  const total = pp.total;
  if (!S.clientRef) S.clientRef = newClientRef();
  const [method, setMethod] = useState('cash');
  const [cash, setCash] = useState(null);
  const [donate, setDonate] = useState(false);
  const [dname, setDname] = useState(S.member ? S.member.name : '');
  const [dphone, setDphone] = useState(S.member ? S.member.phone : '');
  const [sug, setSug] = useState([]);
  const [err, setErr] = useState('');
  const [busy, setBusy] = useState(false);
  const cashRef = useRef(); const nameRef = useRef(); const phoneRef = useRef(); const finRef = useRef();
  useEffect(() => {
    const v = dname.trim();
    if (method !== 'debt' || v.length < 2) { setSug([]); return undefined; }
    const t = setTimeout(async () => { try { setSug(await api.get('/kasir/debtors/suggest?q=' + encodeURIComponent(v))); } catch (e) { setSug([]); } }, 200);
    return () => clearTimeout(t);
  }, [dname, method]);
  const choose = (m) => {
    setMethod(m);
    setTimeout(() => { const r = m === 'cash' ? cashRef : m === 'debt' ? (dname ? phoneRef : nameRef) : finRef; if (r.current) r.current.focus(); }, 0);
  };
  const rounding = method === 'cash' ? pp.cash_rounding || 0 : 0;
  const don = method === 'cash' && donate ? donationFor(total + rounding) : 0;
  const due = total + rounding + don; // tunai dibulatkan ke atas (SA 13 A); QRIS/transfer/utang memakai total asli
  const ok = method === 'cash' ? (cash || 0) >= due : method === 'debt' ? !!dname.trim() : true;
  const submit = async () => {
    if (!ok || busy) return;
    setBusy(true); setErr('');
    const payment = { method };
    if (method === 'cash') { payment.cash_received = cash || 0; if (don > 0) payment.donation = true; }
    if (method === 'debt') { payment.debt_customer = dname.trim(); payment.debt_phone = dphone.trim(); }
    try {
      const r = await api.post('/kasir/sales', { client_ref: S.clientRef, member_id: S.member ? S.member.id : null, lines: cartLines(), payment, expected_total: total });
      S.clientRef = '';
      S.lines = []; S.member = null; S.priced = null; S.sel = -1;
      saveCart();
      closeDialog(dlgId);
      showLast('', '');
      beep('done');
      const printed = await printReceipt(r.receipt);
      S.done = { sale: r.sale, method, printed, priceChanged: r.price_changed };
      emit();
    } catch (e) {
      setBusy(false); setErr(e.message); beep('error');
      if (e.code === 'price_changed') reprice();
    }
  };
  const onKey = (e) => {
    const t = e.target;
    const inText = t.tagName === 'INPUT';
    // Angka 1-4 memilih cara bayar di luar kolom isian; Alt+angka juga jalan saat mengetik di kolom isian.
    const dk = e.altKey ? ({ Digit1: '1', Digit2: '2', Digit3: '3', Digit4: '4' }[e.code] || e.key) : e.key;
    if (!inText || e.altKey) {
      const m = { 1: 'cash', 2: 'qris', 3: 'transfer', 4: 'debt' }[dk];
      if (m) { choose(m); return true; }
    }
    if (e.key === 'Enter' && t === nameRef.current) { phoneRef.current.focus(); return true; }
    if (e.key === 'Enter' && (inText || t === finRef.current || (t.dataset && t.dataset.q))) { submit(); return true; }
    return false;
  };
  const brk = [`Subtotal ${rupiah(pp.gross_total)}`];
  if (pp.promo_discount - (pp.member_price_saving || 0) > 0) brk.push(`Hemat promo −${rupiah(pp.promo_discount - (pp.member_price_saving || 0))}`);
  if (pp.member_price_saving > 0) brk.push(`Harga member −${rupiah(pp.member_price_saving)}`);
  if (pp.member_discount) brk.push(`Diskon member −${rupiah(pp.member_discount)}`);
  if (pp.vat_amount) brk.push(`${vatText(pp)} ${rupiah(pp.vat_amount)}`);
  const label = method === 'cash' ? 'SELESAI & CETAK STRUK' : method === 'debt' ? 'CATAT UTANG & CETAK 2 STRUK' : 'SUDAH DITERIMA, SELESAI';
  return html`<${Dialog} title="Bayar" width=${640} onClose=${() => closeDialog(dlgId)} onKey=${onKey} initialFocus=${cashRef} class="overlay">
    ${brk.length > 1 && html`<div class="text-right text-sm text-ink-2">${brk.join(' · ')}</div>`}
    <div class="flex items-baseline justify-between"><span>${rounding > 0 ? 'Total bayar (tunai)' : 'Total belanja'}</span><b class="text-xl" id="ptotal">${rupiah(due - don)}</b></div>
    ${don > 0 && html`<div class="flex items-baseline justify-between text-ink-2" id="pdon"><span>Donasi</span><span>${rupiah(don)}</span></div><div class="flex items-baseline justify-between"><span>Dibayar</span><b class="text-xl" id="ppaid">${rupiah(due)}</b></div>`}
    ${rounding > 0 && html`<div class="-mt-2 text-right text-sm text-ink-3" id="pround">Dibulatkan dari ${rupiah(total)} (pembulatan +${rupiah(rounding)})</div>`}
    <${MethodButtons} value=${method} onChange=${choose} />
    ${method === 'cash' && html`<div id="pcash" class="grid gap-3 motion-safe:animate-fade-in">
      <label class="field"><span>Uang diterima</span><${MoneyInput} inputRef=${cashRef} name="cash" size="lg" class="text-xl font-bold" value=${cash} onValue=${setCash} /></label>
      ${donationFor(total + rounding) > 0 && html`<button type="button" id="pdonbtn" class=${'btn w-full ' + (donate ? 'on' : '')} aria-pressed=${donate} onClick=${() => { setDonate(!donate); if (cashRef.current) cashRef.current.focus(); }}>${donate ? '✓ ' : ''}Donasi ${rupiah(donationFor(total + rounding))}</button>`}
      <div class="quick flex gap-2">${[['Uang pas', due]].concat(quickAmounts(due).map((v) => [rupiah(v), v])).map(([l, v]) => html`<button type="button" class="btn flex-1" data-q=${v} onClick=${() => { setCash(v); if (cashRef.current) cashRef.current.focus(); }}>${l}</button>`)}</div>
      <${ChangeBox} cash=${cash} total=${due} /></div>`}
    ${(method === 'qris' || method === 'transfer') && html`<div id="pnon" class="msg msg-warn text-lg motion-safe:animate-fade-in">Pastikan pembayaran sudah masuk sebelum lanjut.</div>`}
    ${method === 'debt' && html`<div id="pdebt" class="grid gap-3 motion-safe:animate-fade-in">
      <div class="grid grid-cols-[3fr_2fr] gap-2">
        <label class="field"><span>Nama pembeli (wajib)</span><input ref=${nameRef} name="dname" class="input" autocomplete="off" data-noenter="1" value=${dname} onInput=${(e) => setDname(e.target.value)} /></label>
        <label class="field"><span>Nomor HP (boleh kosong)</span><input ref=${phoneRef} name="dphone" class="input" inputmode="tel" autocomplete="off" value=${dphone} onInput=${(e) => setDphone(e.target.value)} /></label></div>
      ${sug.length > 0 && html`<div id="dsug" class="grid gap-1 rounded border border-line p-1">${sug.map((x) => html`<button type="button" class="flex min-h-ctl items-center gap-2 rounded px-3 text-left hover:bg-canvas"
        onClick=${() => { setDname(x.name); setDphone(x.phone || ''); setSug([]); }}><b>${x.name}</b> ${x.phone || ''} <span class="text-sm text-ink-3">· utang ${rupiah(x.open_total)}</span></button>`)}</div>`}
      <div class="msg msg-warn" id="dinfo">${dname.trim() ? html`Dicatat sebagai <b>utang ${dname.trim()} ${rupiah(total)}</b>. Tidak ada uang masuk ke laci. Struk dicetak 2 lembar: pembeli dan toko.` : 'Ketik nama pembeli yang berutang.'}</div></div>`}
    ${err && html`<div class="msg msg-err motion-safe:animate-shake" id="perr">${err}</div>`}
    <button ref=${finRef} type="button" id="pfinish" class="btn btn-primary min-h-pay w-full rounded-[18px] text-lg font-bold" data-primary disabled=${!ok || busy} onClick=${submit}>
      ${busy ? html`<${Spinner} />` : ''}${label} <kbd>Enter</kbd></button>
  <//>`;
}

export { focusScan };
