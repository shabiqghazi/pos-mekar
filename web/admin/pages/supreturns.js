// Retur ke supplier: daftar dan form (03-layar-admin §8c). Versi Preact.
import { useEffect, useRef, useState } from 'preact/hooks';
import { html, Button, Icon, toast, num, rupiah, PageHead, LinkButton, BackLink, DataTable, Pager, Card, useLoad, useDebounced, ProductPicker, MoneyInput, UnitOptions, baseCost, unitFactor } from '../ui.js';
import { Segmented } from '../../shared/ui/index.js';
import { api, go } from '../lib.js';
import { dateShort, dateTime } from '../../shared/format.js';

const SETTLE = { money: 'Dibayar tunai', offset_debt: 'Potong utang', exchange: 'Tukar barang' };

function ReturnList() {
  const [pg, setPg] = useState(1);
  const [st] = useLoad(() => api.get('/admin/supplier-returns?page=' + pg), [pg]);
  const cols = [{ key: 'created_at', label: 'Waktu', nowrap: 1, render: (x) => dateTime(x.created_at) }, { key: 'number', label: 'Nomor', nowrap: 1 }, { key: 'supplier', label: 'Supplier' },
    { key: 'items', label: 'Barang' }, { key: 'total_value', label: 'Nilai', money: true }, { key: 'settlement', label: 'Penggantian', render: (x) => SETTLE[x.settlement] || x.settlement }, { key: 'reason', label: 'Alasan' }];
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Retur ke supplier" tip="Nilai retur memakai harga beli saat barang itu dibeli."><${LinkButton} href="#/supplier-returns/new" variant="primary">+ Retur baru<//><//>
    ${st.err ? html`<div class="msg msg-err">${st.err}</div>` : st.data && html`<${DataTable} id="t" pageSize=${0} cols=${cols} rows=${st.data.items} empty="Belum ada retur ke supplier." /><${Pager} total=${st.data.total} page=${pg} per=${50} onPage=${setPg} />`}</div>`;
}

const delBtn = (id, fn) => html`<button type="button" class="btn btn-sm btn-ghost" data-del=${id} title="Hapus" onClick=${fn}><${Icon} name="i-x" /></button>`;

function ReturnForm() {
  const [sup] = useLoad(() => api.get('/admin/suppliers'), []);
  const [supplier, setSupplier] = useState('');
  const [reason, setReason] = useState('');
  const [items, setItems] = useState([]); // {key,p,unit_id,qty,options,receipt_item_id}
  const [ex, setEx] = useState([]); // {key,p,unit_id,qty}
  const [settlement, setSettlement] = useState('money');
  const [pv, setPv] = useState(null);
  const [pmsg, setPmsg] = useState('');
  const [busy, setBusy] = useState(false);
  const seq = useRef(0);
  const sid = +supplier || 0;
  const loadOptions = async (it, s) => {
    const options = s ? await api.get(`/admin/supplier-returns/options?supplier_id=${s}&product_id=${it.p.id}`) : [];
    const pick = options.find((o) => o.qty_remaining > 0) || options[0];
    return { ...it, options, receipt_item_id: pick ? pick.receipt_item_id : 0 };
  };
  const onSupplier = async (v) => {
    setSupplier(v);
    setItems(await Promise.all(items.map((it) => loadOptions(it, +v))));
  };
  const addItem = async (p, uid) => {
    if (!sid) { toast('Pilih supplier dulu', 'err'); return; }
    const it = await loadOptions({ key: ++seq.current, p, unit_id: uid || p.units[0].id, qty: 1 }, sid);
    if (!it.options.length) toast(`Belum ada barang datang ${p.name} dari supplier ini`, 'err');
    setItems((xs) => xs.concat([it]));
  };
  const setItem = (i, p) => setItems((xs) => xs.map((x, j) => (j === i ? { ...x, ...p } : x)));
  const setEx1 = (i, p) => setEx((xs) => xs.map((x, j) => (j === i ? { ...x, ...p } : x)));
  const req = {
    supplier_id: sid, reason: reason.trim(), settlement,
    items: items.filter((i) => i.receipt_item_id && i.qty > 0).map((i) => ({ product_id: i.p.id, receipt_item_id: i.receipt_item_id, unit_id: i.unit_id, qty: i.qty })),
    exchange_items: settlement === 'exchange' ? ex.filter((e) => e.qty > 0).map((e) => ({ product_id: e.p.id, unit_id: e.unit_id, qty: e.qty })) : [],
  };
  const key = JSON.stringify(req);
  const dkey = useDebounced(key, 250);
  useEffect(() => {
    const r = JSON.parse(dkey);
    if (!r.supplier_id || !r.items.length || (r.settlement === 'exchange' && !r.exchange_items.length)) { setPv(null); setPmsg(''); return undefined; }
    let live = true;
    api.post('/admin/supplier-returns/preview', r).then((x) => { if (live) { setPv(x); setPmsg(''); } }, (e) => { if (live) { setPv(null); setPmsg(e.message); } });
    return () => { live = false; };
  }, [dkey]);
  const shares = pv && pv.shares ? pv.shares : [];
  const badEx = settlement === 'exchange' && ex.some((e) => !baseCost(e.p));
  const save = async () => {
    if (!req.reason) { toast('Alasan retur wajib diisi', 'err'); return; }
    setBusy(true);
    try {
      const res = await api.post('/admin/supplier-returns', req);
      toast(`Retur ${res.number} disimpan. Nilai ${rupiah(res.total_value)}`, 'ok'); go('#/supplier-returns');
    } catch (e) { toast(e.message, 'err'); setBusy(false); }
  };
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Retur ke supplier"><${BackLink} href="#/supplier-returns" /><//>
    <div class="grid gap-4">
      <${Card} title="1. Supplier"><div class="grid gap-4 md:grid-cols-2">
        <label class="field"><span>Supplier</span><select name="supplier_id" class="input" value=${supplier} onChange=${(e) => onSupplier(e.target.value)}><option value="">Pilih supplier…</option>
          ${(sup.data || []).filter((s) => s.active).map((s) => html`<option value=${String(s.id)}>${s.name}</option>`)}</select></label>
        <label class="field"><span>Alasan</span><input name="reason" class="input" placeholder="mis. kemasan rusak, kedaluwarsa" value=${reason} onInput=${(e) => setReason(e.target.value)} /></label></div><//>
      <${Card} title="2. Barang yang diretur">
        <label class="field"><span>Cari nama atau scan barcode</span><${ProductPicker} onPick=${addItem} kinds=${['goods']} kindMsg="racikan dan koin tidak bisa diretur ke supplier" /></label>
        <div class="overflow-auto rounded-lg border border-line"><table class="tbl"><thead class="bg-canvas/60"><tr><th>Barang</th><th>Nota asal</th><th style="width:150px">Satuan</th><th style="width:110px" class="text-right">Jumlah</th><th class="text-right">Harga beli saat dibeli</th><th class="text-right">Nilai</th><th class="w-12"></th></tr></thead>
          <tbody id="ib">${items.length ? items.map((it, i) => {
            const opt = it.options.find((o) => o.receipt_item_id === it.receipt_item_id);
            const per = opt ? Math.round(opt.unit_cost_c * unitFactor(it.p, it.unit_id) / 100) : 0;
            return html`<tr data-i=${i} key=${it.key}><td>${it.p.name}</td>
              <td><select data-k="receipt_item_id" class="input h-ctl-sm" value=${String(it.receipt_item_id)} onChange=${(e) => setItem(i, { receipt_item_id: +e.target.value })}>
                ${it.options.length ? it.options.map((o) => html`<option value=${String(o.receipt_item_id)}>${o.invoice_no || o.number} · ${dateShort(o.invoice_date || o.created_at)} · sisa ${num(o.qty_remaining)}</option>`) : html`<option value="">Tidak ada nota dari supplier ini</option>`}</select></td>
              <td><select data-k="unit_id" class="input h-ctl-sm" value=${String(it.unit_id)} onChange=${(e) => setItem(i, { unit_id: +e.target.value })}><${UnitOptions} p=${it.p} /></select></td>
              <td><${MoneyInput} class="h-ctl-sm" data-k="qty" placeholder="0" value=${it.qty || null} onValue=${(v) => setItem(i, { qty: v || 0 })} /></td>
              <td class="whitespace-nowrap text-right tabular-nums">${rupiah(per)}</td><td class="whitespace-nowrap text-right tabular-nums">${rupiah(per * it.qty)}</td>
              <td>${delBtn(i, () => setItems((xs) => xs.filter((_, j) => j !== i)))}</td></tr>`;
          }) : html`<tr><td colspan="7" class="text-sm text-ink-3">Pilih supplier, lalu cari barang yang diretur.</td></tr>`}</tbody></table></div>
        <div class="text-sm text-ink-3">Harga beli saat barang ini dibeli. Tidak bisa diubah.</div><//>
      <${Card} title="3. Penggantian">
        <div id="sg"><${Segmented} items=${[['money', 'Uang: dibayar tunai'], ['offset_debt', 'Uang: potong utang'], ['exchange', 'Tukar barang']]} value=${settlement} onChange=${setSettlement} /></div>
        ${settlement === 'exchange' && html`<div id="exbox" class="grid gap-3">
          <label class="field"><span>Barang pengganti: cari atau scan</span><${ProductPicker} name="expick" onPick=${(p, uid) => setEx((xs) => xs.concat([{ key: ++seq.current, p, unit_id: uid || p.units[0].id, qty: 1 }]))} kinds=${['goods']} kindMsg="pengganti harus barang biasa" /></label>
          <div class="overflow-auto rounded-lg border border-line"><table class="tbl"><thead class="bg-canvas/60"><tr><th>Barang pengganti</th><th style="width:150px">Satuan</th><th style="width:110px" class="text-right">Jumlah</th><th class="text-right">Harga beli terakhir</th><th class="text-right">Nilai dicatat</th><th class="w-12"></th></tr></thead>
            <tbody id="eb">${ex.map((e, i) => { const c = baseCost(e.p); const sh = shares[i];
              return html`<tr data-i=${i} key=${e.key} class=${c ? '' : 'warn'}><td>${e.p.name}${!c && html`<div class="text-sm">Barang ini belum punya harga beli. Isi harga beli acuan di data barang dulu.</div>`}</td>
                <td><select data-k="unit_id" class="input h-ctl-sm" value=${String(e.unit_id)} onChange=${(ev) => setEx1(i, { unit_id: +ev.target.value })}><${UnitOptions} p=${e.p} /></select></td>
                <td><${MoneyInput} class="h-ctl-sm" data-k="qty" placeholder="0" value=${e.qty || null} onValue=${(v) => setEx1(i, { qty: v || 0 })} /></td>
                <td class="whitespace-nowrap text-right tabular-nums">${c ? rupiah(Math.round(c * unitFactor(e.p, e.unit_id) / 100)) : '-'}</td><td class="whitespace-nowrap text-right tabular-nums text-ink-3">${sh ? rupiah(sh.value) : '…'}</td>
                <td>${delBtn(i, () => setEx((xs) => xs.filter((_, j) => j !== i)))}</td></tr>`; })}
              ${shares.length > 0 && html`<tr class="font-bold"><td>Total</td><td></td><td></td><td></td><td class="text-right tabular-nums">${rupiah(shares.reduce((a, s) => a + s.value, 0))}</td><td></td></tr>`}</tbody></table></div></div>`}
        <div class="flex items-baseline justify-between text-lg"><span>Nilai retur</span><b id="val">${rupiah(pv ? pv.total_value : 0)}</b></div>
        ${pmsg && html`<div id="pmsg" class="msg msg-err">${pmsg}</div>`}<//>
    </div>
    <div class="mt-4 flex gap-2"><${Button} variant="primary" id="save" disabled=${busy || badEx} onClick=${save}>Simpan retur<//><${LinkButton} href="#/supplier-returns">Batal<//></div>
  </div>`;
}

export function SupplierReturnsPage({ args = [] }) { return args[0] === 'new' ? html`<${ReturnForm} />` : html`<${ReturnList} />`; }
