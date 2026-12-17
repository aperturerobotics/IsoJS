// Thirty thousand nested map helpers overflow the call stack when the
// outermost one steps: entering a helper frame fails.
let h = [1].values();
for (let i = 0; i < 30000; i++) h = h.map(x => x);
let s;
try { h.next(); s = "ok"; } catch (e) { s = e.constructor.name + ":" + e.message; }
s
