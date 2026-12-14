const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
let o = {}; for (let i = 0; i < 40; i++) o = { o };
t(() => JSON.stringify(o).length);
t(() => structuredClone(o) !== o);
