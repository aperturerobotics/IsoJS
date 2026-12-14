const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
const f = (n) => f(n + 1);
t(() => f(0));
const g = (n) => n === 0 ? 0 : 1 + g(n - 1);
t(() => g(100000));
