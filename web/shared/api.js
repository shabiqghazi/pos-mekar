// Klien HTTP API bersama untuk web kasir dan admin (Chrome 109).
// Galat server dilempar sebagai ApiError {message, status, code, fields}.
export class ApiError extends Error {
  constructor(message, status, code, fields) {
    super(message);
    this.status = status;
    this.code = code || '';
    this.fields = fields || {};
  }
}

export function createApi(app) {
  const key = 'posmekar.' + app + '.token';
  let token = '';
  try { token = localStorage.getItem(key) || ''; } catch (e) { /* abaikan */ }
  const listeners = { unauthorized: [], offline: [], online: [] };
  let online = true;

  function setOnline(v) {
    if (v === online) return;
    online = v;
    (v ? listeners.online : listeners.offline).forEach((f) => f());
  }

  async function raw(method, path, body, isForm) {
    const headers = token ? { Authorization: 'Bearer ' + token } : {};
    let payload;
    if (isForm) payload = body;
    else if (body !== undefined) { headers['Content-Type'] = 'application/json'; payload = JSON.stringify(body); }
    let res;
    try {
      res = await fetch('/api' + path, { method, headers, body: payload, cache: 'no-store' });
    } catch (e) {
      setOnline(false);
      throw new ApiError('Tidak terhubung ke server. Periksa kabel jaringan atau komputer server.', 0, 'offline');
    }
    setOnline(true);
    return res;
  }

  async function call(method, path, body, isForm) {
    const res = await raw(method, path, body, isForm);
    const data = await res.json().catch(() => ({}));
    if (res.status === 401 && path !== '/auth/login') {
      setToken('');
      listeners.unauthorized.forEach((f) => f());
    }
    if (!res.ok) throw new ApiError(data.error || ('Galat ' + res.status), res.status, data.code, data.fields);
    return data;
  }

  // download mengunduh file (Excel/PDF) memakai token, lalu memicu simpan di browser.
  async function download(path, fallbackName) {
    const res = await raw('GET', path);
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      throw new ApiError(data.error || ('Galat ' + res.status), res.status, data.code);
    }
    const blob = await res.blob();
    let name = fallbackName || 'unduhan';
    const cd = res.headers.get('Content-Disposition') || '';
    const m = /filename="([^"]+)"/.exec(cd);
    if (m) name = m[1];
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = name;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 2000);
  }

  function setToken(t) {
    token = t || '';
    try {
      if (token) localStorage.setItem(key, token); else localStorage.removeItem(key);
    } catch (e) { /* abaikan */ }
  }

  return {
    get: (p) => call('GET', p),
    post: (p, b) => call('POST', p, b === undefined ? {} : b),
    put: (p, b) => call('PUT', p, b === undefined ? {} : b),
    del: (p) => call('DELETE', p),
    upload: (p, formData) => call('POST', p, formData, true),
    // blob mengambil file (mis. foto nota) memakai token; dipakai untuk <img> lewat URL.createObjectURL.
    blob: async (p) => {
      const res = await raw('GET', p);
      if (!res.ok) { const d = await res.json().catch(() => ({})); throw new ApiError(d.error || ('Galat ' + res.status), res.status, d.code); }
      return res.blob();
    },
    download,
    hasToken: () => !!token,
    setToken,
    isOnline: () => online,
    on: (ev, fn) => listeners[ev].push(fn),
  };
}
