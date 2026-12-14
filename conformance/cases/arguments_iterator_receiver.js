const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
const it = (function () { return arguments[Symbol.iterator]; })(1);
t(() => it.call(1));
t(() => it.call(undefined));
t(() => [...it.call({ length: 2, 0: 'a', 1: 'b' })].join());
