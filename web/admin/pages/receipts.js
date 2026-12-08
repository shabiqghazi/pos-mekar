// Barang datang: daftar, form catat, detail (03-layar-admin §8, SA 09 §1). Versi Preact.
import { useEffect, useRef, useState } from 'preact/hooks';
import { useLeaveGuard, flagField, TA, Tip } from '../ui.js';
import { html, Button, Icon, Segmented, toast, num, rupiah, PageHead, LinkButton, DataTable, Pager, Card, useLoad, Badge, ProductPicker } from '../ui.js';
import { Dialog, MoneyInput, confirmBox } from '../../shared/ui/index.js';
import { api, can, go, iso } from '../lib.js';
import { dateShort, dateTime } from '../../shared/format.js';

const baseCost = (p) => (p.last_cost_c != null ? p.last_cost_c : p.ref_cost_c || 0);
const lastPrice = (p, uid) => { const u = p.units.find((x) => x.id === uid); return Math.round(baseCost(p) * (u ? u.factor : 1) / 100); };
const pctBP = (v) => { const n = parseFloat(String(v).replace(/\./g, '').replace(',', '.')); return isNaN(n) ? 0 : Math.round(n * 100); };

function PayBadge({ x }) {
  if (x.status === 'cancelled') return html`<${Badge} kind="err">DIBATALKAN<//>`;
  if (x.kind === 'opening') return html`<${Badge}>STOK AWAL<//>`;
  if (x.kind === 'supplier_exchange') return html`<${Badge} kind="promo">PENGGANTI RETUR<//>`;
  if (x.payment === 'credit') return html`<${Badge} kind="warn">TEMPO<//> <span class="text-sm text-ink-3">${x.due_date ? dateShort(x.due_date) : ''}</span>`;
  return html`<${Badge} kind="ok">LUNAS<//>`;
}

// ---------------- Daftar ----------------
function ReceiptList() {
  const [page, setPage] = useState(1);
  const [st] = useLoad(() => api.get(`/admin/receipts?page=${page}&from=2000-01-01&to=9999-12-31`), [page]);
  const r = st.data || { items: [], total: 0 };
  const cols = [
    { key: 'created_at', label: 'Dicatat', render: (x) => dateTime(x.created_at) }, { key: 'number', label: 'Nomor', nowrap: 1 },
    { key: 'supplier', label: 'Supplier' }, { key: 'invoice_no', label: 'No. nota' },
    { key: 'item_count', label: 'Baris', num: true, render: (x) => num(x.item_count) },
    { key: 'total', label: 'Total', num: true, render: (x) => rupiah(x.total) },
    { key: 'payment', label: 'Bayar', render: (x) => html`<${PayBadge} x=${x} />` },
  ];
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Barang datang" tip="Catat barang dari supplier sesuai nota. Stok bertambah saat disimpan.">
      <${LinkButton} href="#/receipts/new" variant="primary">+ Catat barang datang<//><//>
    ${st.err && html`<div class="msg msg-err mb-4">${st.err}</div>`}
    <div id="t"><${DataTable} cols=${cols} rows=${r.items} onRow=${(x) => go('#/receipts/' + x.id)} empty=${st.busy ? 'Memuat…' : 'Belum ada barang datang.'} /></div>
    <${Pager} total=${r.total} page=${page} per=${50} onPage=${setPage} />
  </div>`;
}

// Baris ringkasan nota: [kolom isian kiri] label nilai.
function SumRow({ left, label, value, big, sub, id }) {
  return html`<div id=${id} class=${'r grid grid-cols-[1fr_240px_160px] items-center gap-3 ' + (big ? 'mt-1 border-t border-line pt-2 text-lg' : '') + (sub ? ' text-sm text-ink-3' : '')}>
    <span class="flex items-center justify-end gap-2">${left}</span><span class=${sub ? 'text-right' : ''}>${label}</span>
    <b class=${'text-right tabular-nums ' + (big ? 'text-xl' : '')}>${value}</b></div>`;
}

// ---------------- Form catat ----------------
function ReceiptForm() {
  useLeaveGuard();
  const [sup] = useLoad(() => api.get('/admin/suppliers'), []);
  const [h, setH] = useState({ supplier_id: '', invoice_no: '', invoice_date: iso(new Date()), payment: 'paid', due_date: '', note: '' });
  const [lines, setLines] = useState([]);
  const [costs, setCosts] = useState([]);
  const [dkind, setDkind] = useState('amount');
  const [disc, setDisc] = useState(null); // angka (Rp) atau teks (%)
  const [vat, setVat] = useState(null);
  const [nota, setNota] = useState(null);
  const [plan, setPlan] = useState(null);
  const [planErr, setPlanErr] = useState('');
  const [busy, setBusy] = useState(false);
  const [corr, setCorr] = useState(null);
  const pickRef = useRef();
  const seq = useRef(0);
  const setHead = (k, v) => setH((o) => ({ ...o, [k]: v }));

  const reqBody = () => ({
    discount: dkind === 'percent' ? { kind: 'percent', value: pctBP(disc || '') } : { kind: 'amount', value: disc || 0 },
    vat_amount: vat || 0,
    other_costs: costs.map((c) => ({ description: c.description, amount: c.amount || 0, billed_to: c.billed_to, payee: c.billed_to === 'other' ? c.payee : '' })),
    items: lines.map((l) => ({ product_id: l.p.id, unit_id: l.unit_id, qty: l.qty || 0, unit_price: l.unit_price || 0, vat_applicable: l.vat })),
  });
  // Hitung ulang di server (pembagian diskon, PPN, biaya) setelah jeda.
  useEffect(() => {
    const my = ++seq.current;
    setPlan(null);
    if (!lines.length || lines.some((l) => !(l.qty > 0))) { setPlanErr(''); return undefined; }
    const t = setTimeout(async () => {
      try {
        const r = await api.post('/admin/receipts/preview', reqBody());
        if (my === seq.current) { setPlan(r); setPlanErr(''); }
      } catch (e) { if (my === seq.current) setPlanErr(e.message); }
    }, 250);
    return () => clearTimeout(t);
  }, [lines, costs, dkind, disc, vat]);

  const subtotal = lines.reduce((a, l) => a + (l.qty || 0) * (l.unit_price || 0), 0);
  const costSum = (k) => costs.reduce((a, c) => a + (c.billed_to === k ? c.amount || 0 : 0), 0);
  const total = plan ? plan.total : subtotal + costSum('supplier');
  const cs = plan ? plan.other_cost_supplier : costSum('supplier');
  const co = plan ? plan.other_cost_other : costSum('other');

  const setLine = (i, patch) => setLines((ls) => ls.map((l, j) => (j === i ? { ...l, ...patch } : l)));
  const addLine = (p, uid) => {
    const unit = uid || p.units.filter((u) => u.active !== 0).sort((a, b) => b.factor - a.factor)[0].id;
    setLines((ls) => ls.concat([{ key: Math.random(), p, unit_id: unit, qty: 1, unit_price: lastPrice(p, unit), vat: p.vat_taxable !== 0 && p.vat_taxable !== false }]));
    setTimeout(() => { const r = document.querySelectorAll('#lb tr[data-i]'); const q = r[r.length - 1] && r[r.length - 1].querySelector('[data-k=qty]'); if (q) { q.focus(); q.select(); } }, 0);
  };
  const setCost = (i, patch) => setCosts((cs0) => cs0.map((c, j) => (j === i ? { ...c, ...patch } : c)));
  const addCost = () => {
    if (costs.length >= 10) return;
    setCosts((c) => c.concat([{ key: Math.random(), description: '', amount: null, billed_to: 'supplier', payee: '' }]));
    setTimeout(() => { const r = document.querySelectorAll('#cb [data-k=description]'); if (r.length) r[r.length - 1].focus(); }, 0);
  };

  const save = async () => {
    if (!+h.supplier_id) { if (!(TA && flagField('supplier_id', 'Pilih supplier dulu'))) toast('Pilih supplier', 'err'); return; }
    if (!lines.length) { toast('Isi barang dari nota', 'err'); return; }
    const bad = costs.findIndex((c) => !c.description.trim() || !(c.amount > 0));
    if (bad >= 0) { toast(`Biaya ${bad + 1}: isi keterangan dan nilainya, atau hapus barisnya`, 'err'); return; }
    if (nota != null && nota !== total && !(await confirmBox('Total beda dengan nota', html`<div>Total hitungan <b>${rupiah(total)}</b> beda <b>${rupiah(Math.abs(nota - total))}</b> dengan total di nota <b>${rupiah(nota)}</b>. Periksa jumlah, harga, diskon, PPN, dan biaya. Simpan tetap?</div>`, 'Tetap simpan'))) return;
    setBusy(true);
    try {
      const r = await api.post('/admin/receipts', Object.assign({ supplier_id: +h.supplier_id, invoice_no: h.invoice_no.trim(), invoice_date: h.invoice_date, payment: h.payment,
        due_date: h.payment === 'credit' ? h.due_date : '', note: h.note.trim() }, reqBody()));
      toast(`Barang datang ${r.number} disimpan, stok bertambah`, 'ok');
      if (r.corrections && r.corrections.length) setCorr({ list: r.corrections, id: r.receipt_id });
      else go('#/receipts/' + r.receipt_id);
    } catch (e) { toast(e.message, 'err'); }
    setBusy(false);
  };

  const mismatch = nota == null ? null : nota === total ? { ok: true } : { ok: false };
  const unitName = (l) => (l.p.units.find((u) => u.id === l.unit_id) || {}).name || '';
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Catat barang datang"><${LinkButton} href="#/receipts" size="sm">← Kembali<//><//>
    <section class="card grid gap-4">
      <div class="grid gap-4 md:grid-cols-3">
        <label class="field"><span>Supplier</span><select name="supplier_id" class="input" value=${h.supplier_id} onChange=${(e) => setHead('supplier_id', e.target.value)}>
          <option value="">Pilih supplier…</option>${(sup.data || []).filter((s) => s.active).map((s) => html`<option value=${String(s.id)}>${s.name}</option>`)}</select></label>
        <label class="field"><span>Nomor nota</span><input name="invoice_no" class="input" value=${h.invoice_no} onInput=${(e) => setHead('invoice_no', e.target.value)} /></label>
        <label class="field"><span>Tanggal nota</span><input type="date" name="invoice_date" class="input" value=${h.invoice_date} onChange=${(e) => setHead('invoice_date', e.target.value)} /></label>
      </div>
      <label class="field"><span class="sr-only">Barang</span>
        <${ProductPicker} inputRef=${pickRef} onPick=${addLine} kinds=${['goods', 'coin']} kindMsg="racikan tidak punya stok, catat barang datang untuk bahannya" /></label>
      <div class="overflow-auto"><table class="tbl"><thead><tr><th>Barang</th><th style="width:160px">Satuan</th><th style="width:100px" class="text-right">Jumlah</th><th style="width:150px" class="text-right">Harga beli / satuan</th>
        <th style="width:130px" class="text-right">Subtotal</th><th style="width:80px" class="text-center">Kena PPN</th><th style="width:150px" class="text-right">Harga beli akhir/satuan</th><th class="w-12"></th></tr></thead>
        <tbody id="lb">${lines.length ? lines.map((l, i) => {
          const pl = plan && plan.lines[i];
          return html`<tr data-i=${i} key=${l.key}>
            <td>${l.p.name}${l.p.kind === 'coin' && html` <${Badge}>KOIN<//><div class="text-sm text-ink-3">dicatat sebagai Biaya permainan, tanpa harga beli</div>`}</td>
            <td><select data-k="unit_id" class="input h-ctl-sm" value=${String(l.unit_id)} onChange=${(e) => { const u = +e.target.value; setLine(i, { unit_id: u, unit_price: lastPrice(l.p, u) }); }}>
              ${l.p.units.filter((u) => u.active !== 0).map((u) => html`<option value=${String(u.id)}>${u.name}${u.factor > 1 ? ' isi ' + u.factor : ''}</option>`)}</select></td>
            <td><${MoneyInput} class="h-ctl-sm" data-k="qty" placeholder="0" value=${l.qty} onValue=${(v) => setLine(i, { qty: v })} /></td>
            <td><${MoneyInput} class="h-ctl-sm" data-k="unit_price" value=${l.unit_price} onValue=${(v) => setLine(i, { unit_price: v })} /></td>
            <td class="sub whitespace-nowrap text-right tabular-nums">${rupiah((l.qty || 0) * (l.unit_price || 0))}</td>
            <td class="text-center"><input type="checkbox" data-k="vat" class="h-5 w-5 accent-primary" checked=${l.vat} onChange=${(e) => setLine(i, { vat: e.target.checked })} /></td>
            <td class="akhir whitespace-nowrap text-right text-sm tabular-nums text-ink-3">${pl && l.qty ? `${rupiah(pl.unit_cost)}/${unitName(l)}` : ''}</td>
            <td><button type="button" class="btn btn-sm btn-ghost" data-del=${i} title="Hapus" onClick=${() => setLines((ls) => ls.filter((_, j) => j !== i))}><${Icon} name="i-x" /></button></td></tr>`;
        }) : html`<tr><td colspan="8" class="text-sm text-ink-3">Scan atau cari barang dari nota.</td></tr>`}</tbody></table></div>

      <div class="costs grid gap-2">
        <div class="flex flex-wrap items-center gap-3"><b>Biaya lainnya <${Tip} text="Ongkos kirim, bongkar muat, dll. Dibagi ke harga beli barang." label="Biaya lainnya" /></b>${costs.length >= 10 && html`<span class="text-sm text-ink-3" id="costhint">Maksimal 10 biaya</span>`}
          <${Button} size="sm" id="addcost" class="ml-auto" disabled=${costs.length >= 10} onClick=${addCost}>+ Tambah biaya<//></div>
        ${costs.length > 0 && html`<table class="tbl" id="ctab"><thead><tr><th>Keterangan</th><th style="width:150px" class="text-right">Rp</th><th style="width:300px">Dibayar ke</th><th style="width:200px">Penerima (opsional)</th><th class="w-12"></th></tr></thead>
          <tbody id="cb">${costs.map((c, i) => html`<tr data-c=${i} key=${c.key}>
            <td><input data-k="description" class="input h-ctl-sm" placeholder="mis. Ongkos kirim" value=${c.description} onInput=${(e) => setCost(i, { description: e.target.value })} /></td>
            <td><${MoneyInput} class="h-ctl-sm" data-k="amount" value=${c.amount} onValue=${(v) => setCost(i, { amount: v })} /></td>
            <td class="bseg"><${Segmented} items=${[['supplier', 'Ditagih supplier'], ['other', 'Pihak lain']]} value=${c.billed_to} onChange=${(v) => setCost(i, { billed_to: v })} /></td>
            <td>${c.billed_to === 'other' ? html`<input data-k="payee" class="input h-ctl-sm" placeholder="mis. Pak Darto" value=${c.payee} onInput=${(e) => setCost(i, { payee: e.target.value })} />` : html`<span class="text-ink-3">—</span>`}</td>
            <td><button type="button" class="btn btn-sm btn-ghost" data-cdel=${i} title="Hapus" onClick=${() => setCosts((x) => x.filter((_, j) => j !== i))}><${Icon} name="i-x" /></button></td></tr>`)}</tbody></table>`}
      </div>

      <div class="rsum grid gap-2">
        <${SumRow} label="Subtotal" value=${rupiah(plan ? plan.subtotal : subtotal)} id="sub" />
        <${SumRow} left=${html`<span>Diskon nota</span><span id="dseg"><${Segmented} items=${[['amount', 'Rp'], ['percent', '%']]} value=${dkind} onChange=${(v) => { setDkind(v); setDisc(null); }} /></span>
            ${dkind === 'percent' ? html`<input name="discount" class="input h-ctl-sm w-[120px] text-right" inputmode="decimal" placeholder="mis. 5 atau 2,5" value=${disc || ''} onInput=${(e) => setDisc(e.target.value)} />`
              : html`<${MoneyInput} name="discount" class="h-ctl-sm w-[120px]" placeholder="0" value=${disc} onValue=${setDisc} />`}`}
          label="− Diskon" value=${plan && plan.discount_amount ? '−' + rupiah(plan.discount_amount) : 'Rp0'} />
        <${SumRow} left=${html`<span>PPN (sesuai nota)</span><${MoneyInput} name="vat_amount" class="h-ctl-sm w-[140px]" placeholder="0" value=${vat} onValue=${setVat} />`}
          label="+ PPN" value=${rupiah(plan ? plan.vat_amount : 0)} />
        <${SumRow} label="+ Biaya ditagih supplier" value=${rupiah(cs)} id="csupr" />
        ${planErr && html`<div class="msg msg-err" id="planerr">${planErr}</div>`}
        <${SumRow} big label=${html`<b>TOTAL TAGIHAN SUPPLIER</b>`} value=${rupiah(total)} />
        ${co > 0 && html`<${SumRow} sub left=${html`<span class="text-sm">Biaya pihak lain dianggap sudah dibayar di luar aplikasi.</span>`} label="+ Biaya dibayar ke pihak lain" value=${rupiah(co)} />
          <${SumRow} sub label=${html`<b class="text-ink">Nilai barang masuk stok</b>`} value=${html`<span class="text-ink">${rupiah(plan ? plan.inventory_total : total + co)}</span>`} />`}
      </div>

      <div class="grid gap-4 md:grid-cols-3">
        <label class="field"><span>Pembayaran</span><select name="payment" class="input" value=${h.payment} onChange=${(e) => setHead('payment', e.target.value)}><option value="paid">Lunas</option><option value="credit">Tempo (utang)</option></select></label>
        ${h.payment === 'credit' ? html`<label class="field" id="duef"><span>Jatuh tempo</span><input type="date" name="due_date" class="input" value=${h.due_date} onChange=${(e) => setHead('due_date', e.target.value)} onInput=${(e) => setHead('due_date', e.target.value)} /></label>` : html`<span></span>`}
        <label class="field"><span>Total di nota <${Tip} text="Isi total dari nota supplier untuk dicocokkan dengan hitungan di atas." label="Total di nota" /></span><${MoneyInput} name="nota_total" value=${nota} onValue=${setNota} /></label>
      </div>
      ${mismatch && html`<div id="mismatch" class=${'msg ' + (mismatch.ok ? 'msg-ok' : 'msg-warn')}>${mismatch.ok ? '✓ Cocok dengan nota'
        : `Total hitungan ${rupiah(total)} beda ${rupiah(Math.abs(nota - total))} dengan total di nota ${rupiah(nota)}. Periksa jumlah, harga, diskon, PPN, dan biaya ditagih supplier.`}</div>`}
      <label class="field"><span>Catatan (boleh kosong)</span><input name="note" class="input" value=${h.note} onInput=${(e) => setHead('note', e.target.value)} /></label>
    </section>
    <div class="mt-4 flex gap-2"><${Button} variant="primary" id="save" disabled=${busy} onClick=${save}>Simpan, stok bertambah<//><${LinkButton} href="#/receipts">Batal<//></div>
    ${corr && html`<${Dialog} title="Koreksi otomatis" width=${560} onClose=${() => go('#/receipts/' + corr.id)} actions=${html`<${Button} variant="primary" data-primary onClick=${() => go('#/receipts/' + corr.id)}>Oke<//>`}>
      <div class="msg msg-info">${corr.list.map((c) => html`<div>${num(c.qty)} ${c.name} terjual saat stok kosong. Harga pokoknya dikoreksi ke harga beli nota ini.</div>`)}</div><//>`}
  </div>`;
}

// ---------------- Detail ----------------
export function PayDialog({ r, onClose, onDone }) {
  const [amount, setAmount] = useState(r.rest);
  const [d, setD] = useState({ paid_at: iso(new Date()), method: 'cash', note: '' });
  const [err, setErr] = useState('');
  const save = async () => {
    try {
      await api.post(`/admin/receipts/${r.id}/payments`, { amount: amount || 0, ...d });
      toast('Pembayaran dicatat', 'ok'); onDone();
    } catch (e) { setErr(e.message); }
  };
  return html`<${Dialog} title=${'Catat pembayaran · ' + (r.number || r.invoice_no || '')} width=${520} onClose=${onClose}
    actions=${html`<${Button} onClick=${onClose}>Batal<//><${Button} variant="primary" data-primary id="ok" onClick=${save}>Simpan<//>`}>
    <div class="msg msg-info">Sisa utang ${rupiah(r.rest)}</div>
    <label class="field"><span>Nominal</span><${MoneyInput} name="amount" value=${amount} onValue=${setAmount} /></label>
    <div class="grid grid-cols-2 gap-4"><label class="field"><span>Tanggal</span><input type="date" name="paid_at" class="input" value=${d.paid_at} onChange=${(e) => setD({ ...d, paid_at: e.target.value })} /></label>
      <label class="field"><span>Cara bayar</span><select name="method" class="input" value=${d.method} onChange=${(e) => setD({ ...d, method: e.target.value })}><option value="cash">Tunai</option><option value="transfer">Transfer</option></select></label></div>
    <label class="field"><span>Catatan</span><input name="note" class="input" value=${d.note} onInput=${(e) => setD({ ...d, note: e.target.value })} /></label>
    ${err && html`<div class="msg msg-err">${err}</div>`}<//>`;
}

function CancelDialog({ r, onClose, onDone }) {
  const ref = useRef();
  const [err, setErr] = useState('');
  const go2 = async () => {
    const reason = ref.current.value.trim();
    if (!reason) { setErr('Alasan wajib diisi'); return; }
    try { await api.post(`/admin/receipts/${r.id}/cancel`, { reason }); toast('Nota dibatalkan', 'ok'); onDone(); } catch (e) { setErr(e.message); }
  };
  return html`<${Dialog} title=${'Batalkan nota ' + r.number + '?'} width=${520} onClose=${onClose}
    actions=${html`<${Button} onClick=${onClose}>Tidak jadi<//><${Button} variant="danger" data-primary onClick=${go2}>Batalkan nota<//>`}>
    <label class="field"><span>Alasan (wajib)</span><input ref=${ref} name="reason" class="input" /></label>
    ${err && html`<div class="msg msg-err">${err}</div>`}<//>`;
}

function ReceiptDetail({ id }) {
  const [st, reload] = useLoad(() => api.get('/admin/receipts/' + id), [id]);
  const [dlg, setDlg] = useState('');
  if (st.err) return html`<div class="msg msg-err">${st.err}</div>`;
  const r = st.data;
  if (!r) return html`<div class="py-12 text-center text-ink-3">Memuat…</div>`;
  const oc = r.other_costs || [];
  const adj = !!(r.discount_amount || r.vat_amount || oc.length);
  const cols = [{ key: 'name', label: 'Barang' }, { key: 'qty', label: 'Jumlah', num: true, render: (x) => `${num(x.qty)} ${x.unit_name || ''}` },
    { key: 'unit_price', label: 'Harga beli / satuan', num: true, render: (x) => rupiah(x.unit_price) }, { key: 'total', label: 'Subtotal', num: true, render: (x) => rupiah(x.total) },
    ...(adj ? [{ key: 'vat_applicable', label: 'Kena PPN', render: (x) => (x.vat_applicable ? 'Ya' : '-') },
      { key: 'net_total', label: oc.length ? 'Nilai akhir (diskon, PPN, biaya)' : 'Setelah diskon & PPN', num: true, render: (x) => rupiah(x.net_total) }] : []),
    { key: 'qty_remaining', label: 'Sisa di gudang (satuan terkecil)', num: true, render: (x) => `${num(x.qty_remaining)} ${x.base_unit || ''}` }];
  const rows = r.items.concat([{ name: html`<b>Total</b>`, qty: null, total: r.subtotal, net_total: r.inventory_total || r.total, _total: true }]);
  const totalCols = cols.map((c) => (['qty', 'unit_price', 'vat_applicable', 'qty_remaining'].includes(c.key) ? { ...c, render: (x) => (x._total ? '' : c.render(x)) }
    : c.key === 'total' ? { ...c, render: (x) => html`<span class=${x._total ? 'font-bold' : ''}>${rupiah(adj || !x._total ? x.total : r.total)}</span>` }
    : c.key === 'net_total' ? { ...c, render: (x) => html`<span class=${x._total ? 'font-bold' : ''}>${rupiah(x.net_total)}</span>` } : c));
  const done = () => { setDlg(''); reload(); };
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title=${'Barang datang ' + r.number} sub=${`${r.supplier || 'Stok awal'} · nota ${r.invoice_no || '-'} · ${dateShort(r.invoice_date)}`}>
      <${LinkButton} href="#/receipts" size="sm">← Kembali<//>
      ${r.status === 'posted' && r.kind === 'purchase' && html`<${Button} variant="ghost" class="text-danger" id="cancel" onClick=${() => setDlg('cancel')}>Batalkan nota<//>`}
      ${r.payment === 'credit' && r.rest > 0 && can('supplier.debt') && html`<${Button} variant="primary" id="pay" onClick=${() => setDlg('pay')}>Catat pembayaran<//>`}
    <//>
    ${r.status === 'cancelled' && html`<div class="msg msg-err mb-4">Nota dibatalkan: ${r.cancel_reason || ''}</div>`}
    <div id="it" class="grid gap-4">
      <${DataTable} cols=${totalCols} rows=${rows} rowClass=${(x) => (x._total ? 'bg-canvas/60' : '')} />
      ${oc.length > 0 && html`<div><h3 class="mb-2 font-bold">Biaya lainnya</h3><${DataTable} cols=${[{ key: 'description', label: 'Keterangan' }, { key: 'amount', label: 'Rp', num: true, render: (x) => rupiah(x.amount) },
        { key: 'billed_to', label: 'Dibayar ke', render: (x) => (x.billed_to === 'supplier' ? 'Ditagih supplier' : 'Pihak lain') }, { key: 'payee', label: 'Penerima', render: (x) => x.payee || '-' }]} rows=${oc} /></div>`}
      ${adj && html`<div class="rsum card grid gap-2">
        <${SumRow} label="Subtotal" value=${rupiah(r.subtotal)} />
        ${r.discount_amount > 0 && html`<${SumRow} label=${'− Diskon nota' + (r.discount_kind === 'percent' ? ' ' + String(r.discount_value / 100).replace('.', ',') + '%' : '')} value=${rupiah(r.discount_amount)} />`}
        ${r.vat_amount > 0 && html`<${SumRow} label="+ PPN" value=${rupiah(r.vat_amount)} />`}
        ${r.other_cost_supplier > 0 && html`<${SumRow} label="+ Biaya ditagih supplier" value=${rupiah(r.other_cost_supplier)} />`}
        <${SumRow} big label=${html`<b>TOTAL TAGIHAN SUPPLIER</b>`} value=${rupiah(r.total)} />
        ${r.other_cost_other > 0 && html`<${SumRow} sub label="+ Biaya dibayar ke pihak lain" value=${rupiah(r.other_cost_other)} />
          <${SumRow} sub label=${html`<b class="text-ink">Nilai barang masuk stok</b>`} value=${html`<span class="text-ink">${rupiah(r.inventory_total)}</span>`} />`}
      </div>`}
    </div>
    ${r.payment === 'credit' && html`<${Card} class="mt-4" title=${`Pembayaran · sisa ${rupiah(r.rest)}${r.due_date ? ' · jatuh tempo ' + dateShort(r.due_date) : ''}`}>
      <div id="py"><${DataTable} cols=${[{ key: 'paid_at', label: 'Tanggal', render: (x) => dateShort(x.paid_at) }, { key: 'method', label: 'Cara', render: (x) => ({ cash: 'Tunai', transfer: 'Transfer', return_offset: 'Potong retur' }[x.method] || x.method) },
        { key: 'amount', label: 'Nominal', num: true, render: (x) => rupiah(x.amount) }, { key: 'note', label: 'Catatan' }]} rows=${r.payments || []} empty="Belum ada pembayaran." /></div><//>`}
    ${dlg === 'pay' && html`<${PayDialog} r=${r} onClose=${() => setDlg('')} onDone=${done} />`}
    ${dlg === 'cancel' && html`<${CancelDialog} r=${r} onClose=${() => setDlg('')} onDone=${done} />`}
  </div>`;
}

export function ReceiptsPage({ args }) {
  if (args[0] === 'new') return html`<${ReceiptForm} />`;
  if (args[0]) return html`<${ReceiptDetail} id=${+args[0]} key=${args[0]} />`;
  return html`<${ReceiptList} />`;
}
