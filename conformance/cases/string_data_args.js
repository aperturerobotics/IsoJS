// String methods refuse an opaque argument (function, promise, generator,
// iterator) where they read it as data, as psychoscript's data_arg does; a
// replace callback stays allowed.
const out = [];
const t = (i, f) => { try { out.push([i, f()]); } catch (e) { out.push([i, e.name, e.message]); } };
const fn = () => "z", p = Promise.resolve(1), g = (function* () {})();
const methods = [
  "at", "charAt", "charCodeAt", "codePointAt", "concat", "endsWith", "includes", "indexOf",
  "lastIndexOf", "localeCompare", "match", "matchAll", "normalize", "padEnd", "padStart",
  "repeat", "replace", "replaceAll", "search", "slice", "split", "startsWith", "substr",
  "substring", "toLowerCase", "toUpperCase", "trim", "isWellFormed",
];
for (const m of methods) {
  for (const [vn, v] of [["fn", fn], ["p", p], ["g", g]]) {
    t(`${m}(${vn})`, () => String("abcabc"[m](v)));
    t(`${m}("a", ${vn})`, () => String("abcabc"[m]("a", v)));
    t(`${m}(1, ${vn})`, () => String("abcabc"[m](1, v)));
    t(`${m}(${vn}, ${vn})`, () => String("abcabc"[m](v, v)));
  }
}
t("replace re fn", () => "abc".replace(/b/, fn));
t("replace re p", () => "abc".replace(/b/, p));
t("split re fn", () => "abc".split(/b/, fn));
t("concat 2", () => "x".concat("y", fn));
t("recv fn", () => String.prototype.slice.call(fn, 0, 5));
t("recv p", () => String.prototype.slice.call(p, 0, 5));
t("order", () => "x".indexOf({ toString() { throw new Error("conv"); } }, fn));
console.log(JSON.stringify(out));
