const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
const u = new Uint8Array(2);
t(() => u.with(5, 1));
t(() => u.with(-3, 1));
t(() => u.with(1, 9).join());
t(() => Object.defineProperty(u, '5', { value: 1 }));
