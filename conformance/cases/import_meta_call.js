const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
function f() { return import.meta; }
t(() => f());
t(() => { const g = () => import.meta; return g(); });
