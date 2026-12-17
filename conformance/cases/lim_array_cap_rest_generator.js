// limits: array=1000
const t = (name, f) => { try { const r = f(); console.log(name, "ok", r.length) } catch (e) { console.log(name, e.name, e.message) } };
let n = 0, ret = 0;
const it = { [Symbol.iterator]() { return { next() { n++; return { value: n, done: n > 2000 }; }, return() { ret++; return {}; } }; } };
t("rest custom", () => { const [a, ...r] = it; return r; });
console.log(n, ret);
function* g(k) { try { for (let i = 0; i < k; i++) { n++; yield i; } } finally { ret++; } }
n = 0; ret = 0;
t("rest gen", () => { const [a, b, ...r] = g(5000); return r; });
console.log(n, ret);
n = 0; ret = 0;
t("rest gen ok", () => { const [a, ...r] = g(1001); return r; });
console.log(n, ret);
function* h() { for (let i = 0; i < 3000; i++) { try { yield i; } catch (e) { console.log("caught", i, e.message); return; } } }
t("spread catch", () => [...h()]);
t("spread catch pre", () => [1, 2, ...h()]);
t("rest catch", () => { const [...r] = h(); return r; });
function* k() { for (let i = 0; i < 3000; i++) { try { yield i; } catch (e) { if (i > 1002) return; } } }
t("spread retry", () => [...k()]);
const gg = g(2000); gg.next = () => ({ done: true });
n = 0;
t("gen own next", () => [...gg]);
console.log(n);
