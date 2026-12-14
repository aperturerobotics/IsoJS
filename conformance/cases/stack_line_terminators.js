const out = [];
const s1 = "a b";
// c const s0 = 0;
const s2 = "x"; /* e f */
const s3 = "y";
const s4 = "z";const s5 = 1;
try { null.x; } catch (e) { out.push(String(e.stack).split("\n").slice(0, 2)); }
const f = () => { throw new Error("k"); };
try { f(); } catch (e) { out.push(String(e.stack).split("\n").slice(0, 3)); }
return out;
