function t(name, f) { try { var r = f(); console.log(name, typeof r === "string" ? r : JSON.stringify(r)); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
const log = [];
class Src { get [Symbol.iterator]() { log.push("proto get"); return function* () { yield 1; yield 2; }; } }
t("proto", () => [[...new Src()], log.splice(0)]);
t("protoof", () => { const out = []; for (const x of new Src()) out.push(x); return [out, log.splice(0)]; });
t("protodestr", () => { const [a, ...b] = new Src(); return [a, b, log.splice(0)]; });
t("proxy1", () => { let n = 0; const p = new Proxy({}, { get(t, k) { if (k === Symbol.iterator) { n++; return n === 1 ? function* () { yield 9; } : undefined; } } }); return [[...p], n]; });
t("proxy2", () => { const p = new Proxy([1, 2, 3], {}); return [...p]; });
t("proxy3", () => { const p = new Proxy({}, { get(t, k) { if (k === Symbol.iterator) return 4; } }); return [...p]; });
t("proxy4", () => { const p = new Proxy({}, { get(t, k) { if (k === Symbol.iterator) throw new URIError("pt"); } }); for (const x of p); });
t("sp", () => { const u = new URLSearchParams("a=1&b=2"); const it = u[Symbol.iterator](); return [[...it], [...u.keys()], [...u.values()]]; });
t("sp2", () => { const u = new URLSearchParams("a=1&b=2"); const it = u.entries(); it.next = function () { return { done: true }; }; return [...it]; });
t("sp3", () => { const u = new URLSearchParams("a=1&b=2"); const it = u.keys(); Object.defineProperty(it, "next", { get() { log.push("gn"); return () => ({ done: true }); } }); return [[...it], log.splice(0)]; });
t("hd", () => { const h = new Headers({ a: "1", b: "2" }); const [x, y] = h; return [x, y, [...h.keys()]]; });
t("hd2", () => { const h = new Headers({ a: "1" }); const it = h.entries(); for (const e of it) { return e; } });
t("ai1", () => { const a = [1, 2, 3][Symbol.iterator](); a.next = () => ({ done: true }); return [...a]; });
t("ai2", () => { const a = [1, 2, 3][Symbol.iterator](); Object.defineProperty(a, "next", { get() { log.push("an"); return () => ({ done: true }); } }); return [[...a], log.splice(0)]; });
t("mi", () => { const m = new Map([[1, 2]]).entries(); Object.defineProperty(m, "next", { get() { log.push("mn"); return () => ({ done: true }); } }); const [x] = m; return [x, log.splice(0)]; });
t("si", () => { const s = "ab"[Symbol.iterator](); Object.defineProperty(s, "next", { get() { log.push("sn"); return () => ({ done: true }); } }); for (const c of s); return log.splice(0); });
t("close1", () => { const it = { [Symbol.iterator]() { return this; }, next() { return { done: false, value: 1 }; }, get return() { log.push("get ret"); return () => { log.push("ret"); return {}; }; } }; const [a] = it; for (const x of it) break; return log.splice(0); });
t("close2", () => { const it = { [Symbol.iterator]() { return this; }, next() { return { done: false, value: 1 }; }, get return() { throw new RangeError("rg"); } }; const [a] = it; });
t("close3", () => { const it = { [Symbol.iterator]() { return this; }, next() { return { done: false, value: 1 }; }, return() { return 5; } }; for (const x of it) break; });
t("close4", () => { const it = { [Symbol.iterator]() { return this; }, next() { return { done: false, value: 1 }; }, return: 7 }; const [a] = it; });
t("close5", () => { const it = { [Symbol.iterator]() { return this; }, next() { return { done: false, value: 1 }; }, get return() { throw new RangeError("rg2"); } }; try { for (const x of it) throw new Error("body"); } catch (e) { return e.message; } });
t("close6", () => { function* g() { try { yield 1; yield 2; } finally { log.push("fin"); } } const it = g(); it.next(); it.next(); it.next(); const [a] = it; for (const x of g()) break; return log.splice(0); });
t("ys1", () => { const inner = { [Symbol.iterator]() { return this; }, next(v) { return { done: false, value: v }; }, get return() { log.push("yr"); return undefined; }, get throw() { log.push("yt"); return undefined; } }; function* g() { yield* inner; } const it = g(); it.next(); it.next(5); try { it.throw(new Error("x")); } catch (e) { log.push(e.message); } return log.splice(0); });
t("ys2", () => { const inner = { [Symbol.iterator]() { return this; }, next() { return { done: false, value: 1 }; }, return() { return 3; } }; function* g() { yield* inner; } const it = g(); it.next(); return it.return(4); });
t("ys3", () => { const inner = { [Symbol.iterator]() { return this; }, get next() { log.push("ysn"); return () => ({ get done() { log.push("d"); return true; }, get value() { log.push("v"); return 8; } }); } }; function* g() { return yield* inner; } return [[...g()], g().next(), log.splice(0)]; });
