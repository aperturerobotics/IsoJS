// limits: array=3
var out = "";
function t(name, f) { try { var r = JSON.stringify(f()); out += name + " " + r + "\n"; } catch (e) { out += name + " throws " + e.constructor.name + " " + e.message + "\n"; } }
function* four() { try { yield 1; yield 2; yield 3; yield 4; } catch (e) { out += "inner " + e.message + "\n"; return; } finally { out += "fin\n"; } }
t("restGen", () => { var [...r] = four(); return r.length; });
t("restMethod", () => { var [...r] = { [Symbol.iterator]: four }; return r.length; });
t("restHead", () => { var [a, ...r] = { [Symbol.iterator]: four }; return r.length; });
t("arrFrom", () => Array.from({ [Symbol.iterator]: four }).length);
t("callSpread", () => Math.max(...{ [Symbol.iterator]: four }));
t("helperSpread", () => [0, ...[1, 2, 3].values().map(x => x)].length);
t("newSpread", () => new Array(...{ [Symbol.iterator]: four }).length);
console.log(out);
