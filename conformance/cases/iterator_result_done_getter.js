function t(name, f) { try { var r = f(); console.log(name, typeof r === "string" ? r : JSON.stringify(r)); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
const log = [];
function src(n, getterIter) {
  let i = 0;
  const it = { next() { i++; return { get done() { log.push("d" + i); return i > n; }, value: i * 10 }; } };
  const o = {};
  if (getterIter) Object.defineProperty(o, Symbol.iterator, { get() { return () => it; } });
  else o[Symbol.iterator] = () => it;
  return o;
}
for (const g of [false, true]) {
  t("forof" + g, () => { const out = []; for (const x of src(2, g)) out.push(x); return [out, log.splice(0)]; });
  t("spread" + g, () => [[...src(2, g)], log.splice(0)]);
  t("destr" + g, () => { const [a, ...b] = src(3, g); return [a, b, log.splice(0)]; });
  t("ystar" + g, () => { function* q() { return yield* src(2, g); } return [[...q()], log.splice(0)]; });
  t("from" + g, () => [Array.from(src(2, g)), log.splice(0)]);
  t("itfrom" + g, () => [Iterator.from(src(2, g)[Symbol.iterator]()).toArray(), log.splice(0)]);
}
t("ystarval", () => { const inner = { [Symbol.iterator]() { return this; }, next() { return { get done() { return true; }, value: 5 }; } }; function* q() { return yield* inner; } return q().next(); });
const mk = { hd: () => new Headers({ a: "1", b: "2" }).keys(), sp: () => new URLSearchParams("a=1").keys(), ta: () => new Uint8Array([1, 2]).values(), hl: () => [1, 2].values().map(x => x) };
for (const [k, m] of Object.entries(mk)) {
  t(k + " undef", () => { const it = m(); it.next = undefined; return [...it]; });
  t(k + " null", () => { const it = m(); it.next = null; return [...it]; });
  t(k + " gundef", () => { const it = m(); let c = 0; Object.defineProperty(it, "next", { get() { c++; return undefined; } }); try { return [...it]; } catch (e) { return [e.message, c]; } });
  t(k + " gnull1", () => { const it = m(); let c = 0; const real = Object.getPrototypeOf(it).next; Object.defineProperty(it, "next", { get() { c++; return c === 1 ? undefined : real; } }); try { return [[...it], c]; } catch (e) { return [e.message, c]; } });
  t(k + " forundef", () => { const it = m(); it.next = undefined; for (const x of it); });
  t(k + " destrundef", () => { const it = m(); it.next = undefined; const [a] = it; return a; });
  t(k + " fromundef", () => { const it = m(); it.next = undefined; return Array.from(it); });
}
