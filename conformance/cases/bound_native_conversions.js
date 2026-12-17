// A bound built-in as a conversion hook that a built-in calls: Number,
// String, Math and join convert through the binding to the built-in.
const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
const v = { valueOf: Number.prototype.valueOf.bind(41) };
const s = { toString: String.prototype.toUpperCase.bind("up") };
const p = { [Symbol.toPrimitive]: String.prototype.concat.bind("hint:") };
t(() => Number(v));
t(() => Math.max(v, 1));
t(() => String(s));
t(() => [s, s].join("-"));
t(() => String(p));
t(() => Number(p));
t(() => "x".padStart(v % 6, s));
t(() => new Date(v).getTime());
t(() => [1, 2, 3].at({ valueOf: Math.min.bind(null, 2) }));
console.log("end");
