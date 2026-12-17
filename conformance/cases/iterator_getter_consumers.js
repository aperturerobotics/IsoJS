function t(name, f) { try { var r = f(); console.log(name, typeof r === "string" ? r : JSON.stringify(r)); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
function mk(n, log) {
  let i = 0;
  return {
    get next() { log.push("get next"); return function () { i++; return { get done() { log.push("done" + i); return i > n; }, get value() { log.push("value" + i); return i; } }; }; },
  };
}
function src(n, log, getterIter) {
  const o = {};
  if (getterIter) Object.defineProperty(o, Symbol.iterator, { get() { log.push("get iter"); return () => mk(n, log); } });
  else o[Symbol.iterator] = () => mk(n, log);
  return o;
}
for (const g of [false, true]) {
  t("forof" + g, () => { const log = []; const out = []; for (const x of src(2, log, g)) out.push(x); return [out, log]; });
  t("spread" + g, () => { const log = []; return [[...src(2, log, g)], log]; });
  t("destr" + g, () => { const log = []; const [a, b, ...c] = src(3, log, g); return [a, b, c, log]; });
  t("from" + g, () => { const log = []; return [Array.from(src(2, log, g)), log]; });
  t("ystar" + g, () => { const log = []; function* gen() { yield* src(2, log, g); } return [[...gen()], log]; });
  t("call" + g, () => { const log = []; return [Math.max(...src(2, log, g)), log]; });
  t("set" + g, () => { const log = []; return [[...new Set(src(2, log, g))], log]; });
  t("map" + g, () => { const log = []; return [Object.fromEntries([["a", 1]].values()), [...new Map([[1, 2]])], log]; });
}
t("notiter1", () => { const o = {}; Object.defineProperty(o, Symbol.iterator, { get() { return 5; } }); for (const x of o); });
t("notiter2", () => { const o = {}; Object.defineProperty(o, Symbol.iterator, { get() { return 5; } }); return [...o]; });
t("notiter3", () => { const o = {}; Object.defineProperty(o, Symbol.iterator, { get() { throw new RangeError("ig"); } }); return [...o]; });
t("notiter4", () => { const o = {}; Object.defineProperty(o, Symbol.iterator, { get() { return undefined; } }); const [a] = o; });
t("nextthrow", () => { const o = { [Symbol.iterator]() { return { get next() { throw new TypeError("gn"); } }; } }; return [...o]; });
t("valthrow", () => { const o = { [Symbol.iterator]() { return { next() { return { done: false, get value() { throw new SyntaxError("gv"); } }; } }; } }; return [...o]; });
t("donethrow", () => { const o = { [Symbol.iterator]() { return { next() { return { get done() { throw new EvalError("gd"); } }; } }; } }; for (const x of o); });
t("nextnull", () => { const o = { [Symbol.iterator]() { return { next: null }; } }; return [...o]; });
t("nextlate", () => { let c = 0; const it = { [Symbol.iterator]() { return this; } }; Object.defineProperty(it, "next", { get() { c++; let k = 0; return () => ({ done: ++k > 2, value: k }); } }); return [[...it], c]; });
t("asyncfrom", () => { const log = []; let r; Array.fromAsync(src(2, log, true)).then(v => console.log("fa", JSON.stringify(v), JSON.stringify(log))); return "started"; });
t("asyncfor", () => { const log = []; (async () => { const out = []; for await (const x of src(2, log, true)) out.push(x); console.log("fo", JSON.stringify(out), JSON.stringify(log)); })(); return "started"; });
