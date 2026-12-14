const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
const a = {}; a.self = a;
t(() => JSON.stringify(a));
const b = []; b.push(b);
t(() => JSON.stringify(b));
t(() => JSON.stringify({ x: { y: a } }));
t(() => structuredClone(a).self === undefined);
