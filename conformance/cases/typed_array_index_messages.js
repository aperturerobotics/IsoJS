const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
const u = new Uint8Array(2);
t(() => u.with(2, 1));
t(() => u.with(-3, 1));
t(() => new Float64Array(1).with(1, 0));
t(() => u.at(5));
t(() => u.set([1, 2, 3]));
t(() => u.set([1], 2));
t(() => u.subarray(5).length);
