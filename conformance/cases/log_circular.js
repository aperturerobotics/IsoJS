const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
const a = { n: 1 }; a.self = a;
t(() => console.log(a));
const b = [1]; b.push(b);
t(() => console.log(b));
t(() => console.log('x', [a]));
