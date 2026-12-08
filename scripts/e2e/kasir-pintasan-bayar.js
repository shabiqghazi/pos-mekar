// Uji browser (Playwright) terhadap server demo: node scripts/e2e/<file>.js  (go run ./cmd/posmekar -nogui -demo -data <dir> -port 18080)
const { chromium } = require('playwright');
(async () => { const b = await chromium.launch(); const p = await b.newPage({ viewport: { width: 1366, height: 768 } });
p.on('pageerror', (e) => console.log('pageerror', e.message));
p.on('response', (r) => { if (r.url().includes('/api/kasir')) console.log(r.status(), r.url().slice(-50)); });
await p.goto('http://127.0.0.1:18080/kasir/'); await p.fill('[name=username]', 'kasir1'); await p.fill('[name=password]', 'kasir'); await p.keyboard.press('Enter'); await p.waitForTimeout(2500);
await p.keyboard.type('8992628020013'); console.log('val', await p.evaluate(() => document.activeElement.value + '|' + document.activeElement.tagName));
await p.keyboard.press('Enter'); await p.waitForTimeout(800);
console.log('rows', await p.$$eval('tbody tr', e => e.length));
await p.keyboard.press('F9'); await p.waitForTimeout(500);
console.log('dialogs', await p.$$eval('dialog[open]', e => e.length));
await p.keyboard.type('5'); await p.keyboard.press('Alt+4'); await p.waitForTimeout(400);
console.log('debt', await p.$$eval('#pdebt', e => e.length), 'on', await p.$$eval('#methods .on', e => e.map(x => x.dataset.m)));
await p.keyboard.press('Alt+2'); await p.waitForTimeout(300); console.log('on', await p.$$eval('#methods .on', e => e.map(x => x.dataset.m)));
await b.close(); })();
