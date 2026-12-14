const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
let v = 1;
for (let i = 0; i < 2000; i++) v = { v };
t(() => JSON.stringify(v).length);
t(() => console.log(v));
t(() => structuredClone(v) && 1);
