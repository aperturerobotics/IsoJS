// limits: array=1000
const t = (name, f) => { try { const r = f(); console.log(name, "ok", r.length) } catch (e) { console.log(name, e.name, e.message) } };
let n = 0, ret = 0;
const it = { [Symbol.iterator]() { return { next() { n++; return { value: n, done: n > 2000 }; }, return() { ret++; return {}; } }; } };
t("custom", () => [...it]);
console.log(n, ret);
n = 0; ret = 0;
t("custom pre", () => [1, 2, 3, ...it]);
console.log(n, ret);
t("map keys", () => [...new Map(new Array(1001).fill(0).map((_, i) => [i, i])).keys()]);
t("set", () => [...new Set(new Array(1001).fill(0).map((_, i) => i))]);
t("str", () => [..."a".repeat(1001)]);
t("lit after", () => [...new Array(1000).fill(0), 1]);
t("lit after2", () => [...new Array(999).fill(0), 1, 2]);
t("lit hole", () => [...new Array(1000).fill(0), ,]);
n = 0; ret = 0;
function* g() { try { while (true) { n++; yield n; } } finally { ret++; } }
t("gen inf", () => [...g()]);
console.log(n, ret);
n = 0; ret = 0;
t("gen call", () => Math.max(...g()));
console.log(n, ret);
t("from gen", () => { n = 0; return Array.from(g()) });
console.log(n);
