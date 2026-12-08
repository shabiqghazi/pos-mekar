// Member: daftar member dan diskon belanja bertingkat (03-layar-admin §5). Versi Preact.
import { useEffect, useRef, useState } from 'preact/hooks';
import { html, Button, Icon, Segmented, toast, num, PageHead, LinkButton, DataTable, ErrBox, TA, Pager, Card, useLoad, useDebounced, Badge, SearchBox, FormDialog, MoneyInput, Check, failMsg, FieldErr } from '../ui.js';
import { api, can } from '../lib.js';
import { dateShort } from '../../shared/format.js';

const memState = { tab: 'list', q: '', page: 1 };

function MemberDialog({ m, onClose, onDone }) {
  const [f, setF] = useState({ name: m ? m.name : '', phone: m ? m.phone : '', active: m ? !!m.active : true });
  const [err, setErr] = useState({});
  const [busy, setBusy] = useState(false);
  const ref = useRef();
  useEffect(() => { setTimeout(() => ref.current && ref.current.focus(), 0); }, []);
  const save = async () => {
    const req = { name: f.name.trim(), phone: f.phone.trim() };
    if (m) req.active = f.active;
    setBusy(true);
    try { if (m) await api.put('/admin/members/' + m.id, req); else await api.post('/admin/members', req); toast('Member disimpan', 'ok'); onDone(); } catch (e) { setErr(failMsg(e)); setBusy(false); }
  };
  return html`<${FormDialog} title=${m ? 'Ubah member' : 'Tambah member'} onClose=${onClose} onOk=${save} busy=${busy}>
    <div class="grid gap-4">
      <label class="field"><span>Nama</span><input ref=${ref} name="name" class="input" value=${f.name} onInput=${(e) => setF({ ...f, name: e.target.value })} /><${FieldErr} msg=${err.name} /></label>
      <label class="field"><span>Nomor HP</span><input name="phone" class="input" inputmode="tel" value=${f.phone} onInput=${(e) => setF({ ...f, phone: e.target.value })} /><${FieldErr} msg=${err.phone} /></label>
      ${m && html`<${Check} name="active" checked=${f.active} onChange=${(v) => setF({ ...f, active: v })}>Aktif (member nonaktif tidak bisa dipilih di kasir)<//>`}
    </div><//>`;
}

function MemberList({ ver, onEdit }) {
  const [q, setQ] = useState(memState.q);
  const [pg, setPg] = useState(memState.page);
  const dq = useDebounced(q.trim(), 250);
  useEffect(() => { if (dq !== memState.q) { memState.q = dq; memState.page = 1; setPg(1); } }, [dq]);
  memState.page = pg;
  const [st, reload] = useLoad(() => api.get(`/admin/members?q=${encodeURIComponent(dq)}&page=${pg}`), [dq, pg, ver]);
  const cols = [{ key: 'name', label: 'Nama', render: (x) => html`<b>${x.name}</b>` }, { key: 'phone', label: 'HP', nowrap: 1 }, { key: 'created_at', label: 'Daftar', nowrap: 1, render: (x) => dateShort(x.created_at) },
    { key: 'sales_count', label: 'Transaksi', int: true }, { key: 'total_spent', label: 'Total belanja', money: true },
    { key: 'active', label: 'Status', render: (x) => (x.active ? html`<${Badge} kind="ok">AKTIF<//>` : html`<${Badge}>NONAKTIF<//>`) }];
  return html`<div class="grid gap-3">
    <div class="flex"><${SearchBox} value=${q} onInput=${setQ} placeholder="Cari nama atau nomor HP" /></div>
    ${st.err && (TA ? html`<${ErrBox} msg=${st.err} onRetry=${reload} />` : html`<div class="msg msg-err">${st.err}</div>`)}
    ${st.data && html`<${DataTable} id="t" cols=${cols} rows=${st.data.items} onRow=${onEdit} actions=${(x) => [['Ubah', () => onEdit(x)]]} empty="Belum ada member." />
      <${Pager} total=${st.data.total} page=${pg} per=${50} onPage=${setPg} />`}
  </div>`;
}

function Tiers() {
  const [st] = useLoad(() => api.get('/admin/member-tiers'), []);
  const [rows, setRows] = useState(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => { if (st.data) setRows(st.data.map((t) => ({ min_total: t.min_total, kind: t.kind, value: t.kind === 'percent' ? String(t.value / 100).replace('.', ',') : t.value }))); }, [st.data]);
  if (st.err) return html`<div class="msg msg-err">${st.err}</div>`;
  if (!rows) return null;
  const setRow = (i, p) => setRows((rs) => rs.map((r, j) => (j === i ? { ...r, ...p } : r)));
  const pct = (v) => parseFloat(String(v || '').replace(',', '.')) || 0;
  const save = async () => {
    setBusy(true);
    try {
      await api.put('/admin/member-tiers', rows.map((r) => ({ min_total: r.min_total || 0, kind: r.kind, value: r.kind === 'percent' ? Math.round(pct(r.value) * 100) : r.value || 0 })));
      toast('Diskon belanja disimpan', 'ok');
    } catch (e) { failMsg(e); }
    setBusy(false);
  };
  return html`<${Card} title="Diskon belanja member" class="max-w-[820px]">
    <p class="-mt-2 text-sm text-ink-3">Berlaku jika member dipilih di kasir. Hanya tingkat tertinggi yang tercapai yang dipakai.</p>
    <div class="overflow-auto rounded-lg border border-line"><table class="tbl"><thead class="bg-canvas/60"><tr><th>Belanja minimal</th><th style="width:180px">Jenis</th><th style="width:180px">Nilai</th><th class="w-12"></th></tr></thead>
      <tbody id="tb">${rows.length ? rows.map((r, i) => html`<tr data-i=${i}>
        <td><${MoneyInput} class="h-ctl-sm" data-k="min_total" value=${r.min_total || null} onValue=${(v) => setRow(i, { min_total: v || 0 })} /></td>
        <td><select data-k="kind" class="input h-ctl-sm" value=${r.kind} onChange=${(e) => setRow(i, { kind: e.target.value, value: e.target.value === 'percent' ? '' : null })}>
          <option value="percent">Persen (%)</option><option value="amount">Potongan Rp</option></select></td>
        <td>${r.kind === 'percent' ? html`<div class="relative"><input data-k="value" class="input h-ctl-sm pr-[32px] text-right" inputmode="decimal" placeholder="mis. 2,5" value=${r.value} onInput=${(e) => setRow(i, { value: e.target.value })} /><span class="pointer-events-none absolute right-3 top-0 flex h-ctl-sm items-center text-ink-3">%</span></div>`
          : html`<${MoneyInput} class="h-ctl-sm" data-k="value" value=${r.value || null} onValue=${(v) => setRow(i, { value: v || 0 })} />`}</td>
        <td><button type="button" class="btn btn-sm btn-ghost" data-del=${i} title="Hapus" onClick=${() => setRows((rs) => rs.filter((_, j) => j !== i))}><${Icon} name="i-x" /></button></td></tr>`)
      : html`<tr><td colspan="4" class="text-sm text-ink-3">Belum ada tingkat diskon.</td></tr>`}</tbody></table></div>
    <div class="flex gap-2"><${Button} id="add" onClick=${() => setRows((rs) => rs.concat([{ min_total: 0, kind: 'percent', value: '' }]))}>+ Tambah tingkat<//>
      <span class="flex-1"></span><${Button} variant="primary" id="save" disabled=${busy} onClick=${save}>Simpan<//></div>
  <//>`;
}

export function MembersPage() {
  const [tab, setTab] = useState(memState.tab);
  const [dlg, setDlg] = useState(null);
  const [ver, setVer] = useState(0);
  const go = (v) => { memState.tab = v; setTab(v); };
  return html`<div class="motion-safe:animate-page-in">
    <${PageHead} title="Member">
      ${can('import.run') && html`<${LinkButton} href="#/import/members">Impor Excel<//>`}
      <${Button} variant="primary" id="addm" onClick=${() => setDlg({ m: null })}>+ Tambah member<//><//>
    <div class="mb-4" id="tabs"><${Segmented} items=${[['list', 'Daftar member'], ['tiers', 'Diskon belanja']]} value=${tab} onChange=${go} /></div>
    ${tab === 'list' ? html`<${MemberList} ver=${ver} onEdit=${(m) => setDlg({ m })} />` : html`<${Tiers} />`}
    ${dlg && html`<${MemberDialog} m=${dlg.m} onClose=${() => setDlg(null)} onDone=${() => { setDlg(null); setVer((v) => v + 1); if (tab !== 'list') go('list'); }} />`}
  </div>`;
}
