function t(name, f) { try { var r = f(); console.log(name, typeof r === "string" ? r : JSON.stringify(r)); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
const makers = {
  sp: () => new URLSearchParams("a=1&b=2").keys(),
  hd: () => new Headers({ a: "1", b: "2" }).values(),
  ta: () => new Uint8Array([5, 6]).values(),
  bf: () => Buffer.from([7, 8]).entries(),
  ar: () => [1, 2].values(),
};
for (const [k, mk] of Object.entries(makers)) {
  const patch = (it, log) => { let n = 0; Object.defineProperty(it, "next", { get() { log.push("g"); return () => (++n > 1 ? { done: true } : { done: false, value: "p" + n }); } }); return it; };
  const own = (it) => { let n = 0; it.next = () => (++n > 1 ? { done: true } : { done: false, value: "o" + n }); return it; };
  t(k + " spread", () => { const log = []; return [[...patch(mk(), log)], log]; });
  t(k + " spreadown", () => [...own(mk())]);
  t(k + " forof", () => { const log = []; const out = []; for (const x of patch(mk(), log)) out.push(x); return [out, log]; });
  t(k + " destr", () => { const log = []; const [a, b] = patch(mk(), log); return [a, b, log]; });
  t(k + " rest", () => { const log = []; const [...r] = patch(mk(), log); return [r, log]; });
  t(k + " from", () => { const log = []; return [Array.from(patch(mk(), log)), log]; });
  t(k + " args", () => { const log = []; return [((...a) => a)(...patch(mk(), log)), log]; });
  t(k + " set", () => { const log = []; return [[...new Set(patch(mk(), log))], log]; });
  t(k + " ystar", () => { const log = []; function* g(i) { yield* i; } return [[...g(patch(mk(), log))], log]; });
  t(k + " ownforof", () => { const out = []; for (const x of own(mk())) out.push(x); return out; });
  t(k + " helper", () => { const log = []; return [patch(mk(), log).map(x => x).toArray(), log]; });
  t(k + " itfrom", () => { const log = []; return [Iterator.from(patch(mk(), log)).toArray(), log]; });
  t(k + " plain", () => { const it = mk(); return [it.next(), [...it]]; });
}
