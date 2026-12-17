// URL.prototype.href's setter half, taken from its descriptor, as the
// setter of a program accessor and called on other receivers (ops.rs 452).
const d = Object.getOwnPropertyDescriptor(URL.prototype, 'href');
const u = new URL('https://a.example/x');
const steps = [
  () => { Object.defineProperty(u, 'h2', { set: d.set, get: d.get, configurable: true }); return 'defined'; },
  () => { u.h2 = 'https://b.example/y'; return u.href; },
  () => { d.set.call(u, 'https://c.example/z'); return u.href; },
  () => d.set.call({}, 'https://d.example/'),
  () => { const o = Object.create(u); o.href = 'https://f.example/'; return u.href + ' ' + o.href; },
  () => { const o = { a: 1 }; Object.defineProperty(o, 'h4', { set: d.set }); o.h4 = 'https://g.example/'; return 'o ok'; },
];
for (const s of steps) { try { console.log(s()); } catch (e) { console.log(String(e)); } }
