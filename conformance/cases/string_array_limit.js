// limits: array=3
// split on each path, Math.sumPrecise and localeCompare locale lists stop
// at the array limit.
let out = "";
const t = (name, f) => { try { out += name + " " + JSON.stringify(f()) + "\n"; } catch (e) { out += name + " " + e.constructor.name + " " + e.message + "\n"; } };
t("splitChar", () => "a,b,c,d,e".split(","));
t("splitStr", () => "a--b--c--d--e".split("--"));
t("splitChar3", () => "a,b,c".split(","));
t("splitLimit", () => "a,b,c,d,e".split(",", 2));
t("splitEmpty", () => "abcde".split(""));
t("sumPrecise", () => Math.sumPrecise([1, 2, 3, 4]));
t("sumPreciseIt", () => Math.sumPrecise(new Set([1, 2, 3, 4])));
t("sumPrecise3", () => Math.sumPrecise(new Set([1, 2, 3])));
t("lc", () => "a".localeCompare("b", { length: 4 }));
t("split16", () => "é,b,c,d".split(","));
t("split16Str", () => "é--b--c--d".split("--"));
t("split16Three", () => "é,b,c".split(","));
t("splitWtf", () => "\ud800,b,c,d".split(",").length);
t("splitWtfSep", () => "a\ud800b\ud800c\ud800d".split("\ud800").length);
console.log(out);
