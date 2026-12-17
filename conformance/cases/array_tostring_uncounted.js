const ts = Array.prototype.toString;
const t = (name, f) => { try { console.log(name, JSON.stringify(f())) } catch (e) { console.log(name, e.name, e.message) } };
t("iter spread", () => { const a = [1, 2]; a[Symbol.iterator] = ts; return [...a] });
t("iter for", () => { const a = [1, 2]; a[Symbol.iterator] = ts; for (const x of a) return x });
t("iter from", () => { const a = [1, 2]; a[Symbol.iterator] = ts; return Array.from(a) });
t("iter set", () => { const a = [1, 2]; a[Symbol.iterator] = ts; return new Set(a).size });
