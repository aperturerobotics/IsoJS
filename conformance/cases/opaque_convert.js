// Conversions that reach an opaque value through ToPrimitive keep it, as
// psychoscript's primitive_of does, and then read it without its methods:
// keys, sorting, Date, BigInt, and locale formatting.
const out = [];
const t = (i, f) => { try { out.push([i, f()]); } catch (e) { out.push([i, e.name, e.message]); } };
const fn = () => 1, p = Promise.resolve(1), g = (function* () {})(), it = [1].values();
fn[Symbol.toPrimitive] = () => "fp";
for (const [n, v] of [["fn", fn], ["p", p], ["g", g], ["it", it]]) {
  t(`set key ${n}`, () => { const o = {}; o[v] = 1; return Object.keys(o); });
  t(`get key ${n}`, () => ({ [String(v)]: 5 })[v]);
  t(`in ${n}`, () => v in { "[object Promise]": 1 });
  t(`delete key ${n}`, () => { const o = { [String(v)]: 1 }; delete o[v]; return Object.keys(o).length; });
  t(`sort ${n}`, () => [v, "a", 3].sort().map(String));
  t(`Date ${n}`, () => String(new Date(v).getTime()));
  t(`Date.UTC ${n}`, () => Date.UTC(v));
  t(`BigInt ${n}`, () => String(BigInt(v)));
  t(`Number ${n}`, () => Number(v));
  t(`Math.max ${n}`, () => Math.max(v, 1));
  t(`toFixed ${n}`, () => (1.5).toFixed(v));
  t(`map key ${n}`, () => new Map([[v, 1]]).get(v));
  t(`arr idx ${n}`, () => [1, 2][v]);
  t(`localeCompare ${n}`, () => "a".localeCompare(v));
  t(`isFinite ${n}`, () => isFinite(v));
  t(`String.raw ${n}`, () => String.raw({ raw: ["a", "b"] }, v));
  t(`fromCharCode ${n}`, () => String.fromCharCode(v));
  t(`setYear ${n}`, () => new Date(0).setUTCFullYear(v));
  t(`toLocale ${n}`, () => (1).toLocaleString(v));
  t(`Symbol ${n}`, () => String(Symbol(v)));
  t(`json key ${n}`, () => JSON.stringify({ a: 1 }, [v]));
  t(`array len ${n}`, () => { const a = [1]; a.length = v; return a.length; });
  t(`switch ${n}`, () => { switch (v) { case "x": return 1; default: return 2; } });
  t(`not ${n}`, () => !v);
  t(`typeof ${n}`, () => typeof v);
}
console.log(JSON.stringify(out));
