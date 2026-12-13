// An opaque value (function, promise, generator, iterator) converts to text
// and number without consulting its own methods, as psychoscript's
// string_of and number_of: a function to its source, others to a tag.
const out = [];
const t = (i, f) => { try { out.push([i, f()]); } catch (e) { out.push([i, e.name, e.message]); } };
function named(a) { return a; }
const arrow = (x) => x * 2;
const fnOver = () => 1;
fnOver.toString = () => "over";
fnOver[Symbol.toPrimitive] = () => "prim";
fnOver.valueOf = () => 42;
const g = (function* () {})();
g.toString = () => "gen over";
const p = Promise.resolve(1);
p.toString = () => "promise over";
const it = [1][Symbol.iterator]();
it[Symbol.toPrimitive] = () => 7;
const vals = {
  named, arrow, fnOver, g, p, it, cls: class K { m() {} }, bound: named.bind(null),
  native: Math.max, ag: (async function* () {})(), mi: new Map().entries(),
  si: new Set().values(), str: "ab"[Symbol.iterator](), h: [1].values().map((x) => x),
  from: Iterator.from({ next() { return { done: true }; } }),
};
for (const [n, v] of Object.entries(vals)) {
  t(`String ${n}`, () => String(v));
  t(`tpl ${n}`, () => `${v}`);
  t(`Number ${n}`, () => Number(v));
  t(`join ${n}`, () => [v].join());
  t(`key ${n}`, () => Object.keys({ [v]: 1 })[0]);
  t(`concat ${n}`, () => "x".concat(v));
  t(`parseInt ${n}`, () => parseInt(v));
  t(`isNaN ${n}`, () => isNaN(v));
}
console.log(JSON.stringify(out));
