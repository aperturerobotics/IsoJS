const out = [];
const tag = x => Object.prototype.toString.call(x);
function t(name, fn) { try { out.push(name + ": " + JSON.stringify(fn())); } catch (e) { out.push(name + ": " + e.name + ": " + e.message); } }
function* g() { yield 1; yield 2 }
const gi = g();
t("gen same", () => [Iterator.from(gi) === gi, tag(Iterator.from(gi))]);
t("array", () => { const i = Iterator.from([1, 2]); return [tag(i), [...i], Object.getPrototypeOf(i) === Object.getPrototypeOf([].values())] });
t("array iter same", () => { const a = [1].values(); return [Iterator.from(a) === a, tag(Iterator.from(a))] });
t("string", () => { const i = Iterator.from("ab"); return [tag(i), [...i]] });
t("set", () => { const i = Iterator.from(new Set([3])); return [tag(i), [...i]] });
t("map", () => { const i = Iterator.from(new Map([[1, 2]])); return [tag(i), [...i]] });
t("plain next", () => { let n = 0; const i = Iterator.from({ next() { return { done: n > 1, value: n++ } } }); return [tag(i), [...i]] });
t("calls", () => { const log = []; const inh = Object.create(Iterator.prototype); inh[Symbol.iterator] = () => { log.push("called"); return [9].values() }; const r = Iterator.from(inh); return [r === inh, log] });
t("custom iterable", () => { const log = []; const o = { [Symbol.iterator]() { log.push("it"); return { next() { log.push("next"); return { done: true } } } } }; const i = Iterator.from(o); log.push("made"); [...i]; return [tag(i), log] });
t("bad", () => Iterator.from(5));
t("null", () => Iterator.from(null));
t("str obj", () => tag(Iterator.from(new String("ab"))));
t("helper methods", () => { const i = Iterator.from([1, 2, 3]); return [typeof i.map, typeof i.next, typeof i.return, i.map(x => x * 2).toArray()] });
t("return", () => { const i = Iterator.from([1, 2]); i.next(); return [i.return(), i.next()] });
return out;
