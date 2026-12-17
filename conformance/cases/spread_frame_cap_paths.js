// limits: array=3
var out = "";
function t(name, f) { try { var r = JSON.stringify(f()); out += name + " " + r + "\n"; } catch (e) { out += name + " throws " + e.constructor.name + " " + e.message + "\n"; } }
function* four() { try { yield 1; yield 2; yield 3; yield 4; } catch (e) { out += "inner " + e.message + "\n"; return; } finally { out += "fin\n"; } }
function* three() { yield 1; yield 2; yield 3; }
t("gen", () => [0, ...three()].length);
t("method", () => [0, ...{ [Symbol.iterator]: three }].length);
t("set", () => [0, ...new Set([1, 2, 3])].length);
t("arrIter", () => [0, ...[1, 2, 3].values()].length);
t("str", () => [0, ..."abc"].length);
t("helper", () => [0, ...[1, 2, 3].values().map(x => x)].length);
t("nativeNext", () => [0, ...{ [Symbol.iterator]() { return [1, 2, 3].values(); } }].length);
t("direct", () => [...four()].length);
t("method", () => [...{ [Symbol.iterator]: four }].length);
t("methodPre", () => [0, ...{ [Symbol.iterator]: four }].length);
console.log(out);
