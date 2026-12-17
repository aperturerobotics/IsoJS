function t(name, f) { try { var r = f(); console.log(name, typeof r === "string" ? r : JSON.stringify(r)); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
const P = (x) => Object.getPrototypeOf(x);
t("protos", () => { const a = P([].values()), u = P(new Uint8Array(1).values()), s = P(new URLSearchParams().keys()), h = P(new Headers().keys()), m = P(new Map().keys()); return [a === u, u === s, s === h, a === m, P(a) === P(m), Object.getOwnPropertyNames(u), typeof Iterator !== "undefined" && P(a) === Iterator.prototype, Object.prototype.toString.call(new URLSearchParams().keys())]; });
t("nonc", () => { const it = new Uint8Array([1]).values(); it.next = 5; return [...it]; });
t("nonc2", () => { const it = new URLSearchParams("a=1").keys(); it.next = 5; for (const x of it); });
t("nonc3", () => { const it = new Headers({ a: "1" }).keys(); it.next = undefined; const [a] = it; });
t("symov", () => { const it = new Uint8Array([1, 2]).values(); it[Symbol.iterator] = () => [9][Symbol.iterator](); return [...it]; });
t("ret", () => { const log = []; const it = new Uint8Array([1, 2, 3]).values(); it.return = () => { log.push("ret"); return {}; }; const [a] = it; for (const x of it) break; return [a, log]; });
t("ret2", () => { const log = []; const it = new URLSearchParams("a=1&b=2").keys(); it.return = () => { log.push("ret"); return {}; }; const [a] = it; return [a, log]; });
t("srcu8", () => { const u = new Uint8Array([1, 2]); return [[...u], Array.from(u), Math.max(...u)]; });
t("u8ownsym", () => { const u = new Uint8Array([1, 2]); u[Symbol.iterator] = function* () { yield 7; }; return [...u]; });
const saved = P(new Uint8Array(1).values()).next;
t("pnext", () => { let c = 0; const p = P(new Uint8Array(1).values()); p.next = function () { c++; return saved.call(this); }; const r = [[...new Uint8Array([1, 2])], [...new URLSearchParams("a=1").keys()], [...[1, 2]], [...[1, 2].values()], [...new Map([[1, 2]]).keys()], c]; p.next = saved; return r; });
t("pnext2", () => { let c = 0; const p = P(new Uint8Array(1).values()); p.next = function () { c++; return saved.call(this); }; const out = []; for (const x of new Uint8Array([1, 2])) out.push(x); const [a, b] = new URLSearchParams("a=1&b=2"); p.next = saved; return [out, a, b, c]; });
t("mixed", () => { const it = new Uint8Array([1, 2, 3]).values(); it.next(); return [...it]; });
t("helper", () => { const it = new Uint8Array([1, 2, 3]).values(); let c = 0; it.next = function () { c++; return saved.call(this); }; return [it.map(x => x * 2).toArray(), it.toArray(), c]; });
