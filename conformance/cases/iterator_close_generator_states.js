const L = (...a) => console.log(...a.map((x) => (typeof x === "string" ? x : JSON.stringify(x))));
function t(name, f) { try { L(name, f()); } catch (e) { L(name, "throws", e.constructor.name, e.message); } }
function* gen() { yield 1; yield 2; }
function* fin() { try { yield 1; } finally { L("fin"); } }
t("emptyNew", () => { const g = gen(); const [] = g; return g.next(); });
t("emptyFin", () => { const g = fin(); const [] = g; return g.next(); });
t("emptyStarted", () => { const g = fin(); g.next(); const [] = g; return g.next(); });
t("emptyDone", () => { const g = gen(); [...g]; const [] = g; return g.next(); });
t("selfClose", () => { let it; function* s() { const [] = it; yield 1; } it = s(); return it.next(); });
t("selfCloseFor", () => { let it; function* s() { for (const x of it) break; yield 1; } it = s(); return it.next(); });
t("selfCloseYield", () => { let it; function* s() { yield 0; const [] = it; } it = s(); it.next(); return it.next(); });
t("getRet7", () => { const it = { [Symbol.iterator]() { return this; }, next() { return { done: false, value: 1 }; }, get return() { return 7; } }; const [a] = it; return a; });
t("getRet7for", () => { const it = { [Symbol.iterator]() { return this; }, next() { return { done: false, value: 1 }; }, get return() { return "s"; } }; for (const x of it) break; });
t("getRet7quiet", () => { const it = { [Symbol.iterator]() { return this; }, next() { return { done: false, value: 1 }; }, get return() { return 7; } }; try { for (const x of it) throw new Error("body"); } catch (e) { return e.message; } });
t("ystarDoneRet", () => { const inner = gen(); function* o() { return yield* inner; } const g = o(); const a = g.next(); inner.return(9); return [a, g.return(5), g.next()]; });
t("ystarDoneThrow", () => { const inner = gen(); function* o() { try { return yield* inner; } catch (e) { return "caught " + e; } } const g = o(); const a = g.next(); inner.return(9); return [a, g.throw("x"), g.next()]; });
t("ystarRunRet", () => { let g; function* inner() { yield 1; } const i = inner(); function* o() { yield* i; } g = o(); g.next(); i.next(); return [g.return(3), g.next()]; });
