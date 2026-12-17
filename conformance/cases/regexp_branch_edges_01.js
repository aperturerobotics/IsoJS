// RegExp corners: lone surrogate patterns, named references around
// classes and plain groups, match indices for groups that did not take
// part, and String methods given undefined.
function t(label, f) { try { console.log(label, JSON.stringify(f())) } catch (e) { console.log(label, e.name, e.message) } }
t("lone u", () => new RegExp("\uD800", "u").test("x\uD800"))
t("lone v", () => new RegExp("[\uDC00]", "v").exec("\uDC00").index)
t("ref class", () => /[a](b)\k<n>(?<n>c)/.exec("abc"))
t("ref nested", () => /[[a]](?<n>b)\k<n>/v.exec("abb")[0])
t("ref class bracket", () => /(?<n>x)[\]k<n>]\k<n>/.exec("x]x")[0])
t("ref plain groups", () => /(a)(?:b)(?<n>c)\k<n>(d)/.exec("abccd").length)
t("bad name", () => new RegExp("(?<\\uD800>a)"))
t("bad name u", () => new RegExp("(?<a\\u{1F600}>a)", "u"))
t("d unmatched", () => /(a)|(b)/d.exec("b").indices)
t("d named unmatched", () => /(?<x>a)|(?<y>b)/d.exec("b").indices.groups)
t("d no groups", () => { const m = /a/d.exec("a"); return [m.indices, "groups" in m.indices, m.indices.groups] })
t("empty source", () => new RegExp(new RegExp(""), "g").source)
t("empty source2", () => new RegExp(/(?:)/, "i").toString())
t("ctor undef", () => new RegExp(undefined).source)
t("match undef", () => "abc".match(undefined))
t("search undef", () => "abc".search(undefined))
t("matchAll undef", () => [..."ab".matchAll(undefined)].length)
t("$10 unmatched", () => "ab".replace(/(a)(b)(c)?(d)?(e)?(f)?(g)?(h)?(i)?(x)?/, "[$10|$2|$11]"))
t("split end", () => "ab".split(/$/))
t("split end u", () => "ab\u{1F600}".split(/$/u))
t("sticky past", () => { const r = /a/y; r.lastIndex = 9; return [r.test("aa"), r.lastIndex] })
const r = /a/g
let n = 0
Object.defineProperty(r, "constructor", { get() { n++; return RegExp } })
console.log("ctor getter", RegExp(r) === r, n)
const s = /b/
Object.defineProperty(s, "constructor", { get() { n++; return Object } })
console.log("ctor other", RegExp(s) === s, String(RegExp(s)), n)
