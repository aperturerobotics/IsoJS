// String edges: String.raw past the string limit and over string and
// array-like raw parts, charCodeAt, at, indexOf and lastIndexOf at their
// bounds, replace with a callback past the string limit or throwing in its
// conversion, and localeCompare locale lists past the array limit.
const out = [];
const t = (name, f) => { try { const r = f(); out.push([name, typeof r === "string" && r.length > 50 ? r.length : r]); } catch (e) { out.push([name, e.constructor.name, e.message]); } };
const big = "x".repeat(1000);
t("rawLimit", () => String.raw({ raw: Array(20000).fill(big) }, ...Array(19999).fill("")).length);
t("rawStr", () => String.raw({ raw: "abc" }, 1, 2, 3, 4));
t("rawLen", () => String.raw({ raw: { length: 3, 0: "a", 2: "c" } }, 1, 2));
t("ccaNeg", () => "abc".charCodeAt(-1));
t("ccaNegObj", () => "abc".charCodeAt({ valueOf() { return -1; } }));
t("atPast", () => ["abc".at(5), "abc".at(-5), "é".at(1)]);
t("idxFrom", () => ["abc".indexOf("b", 10), "abc".indexOf("", 10), "éa".indexOf("a", 10), "é".indexOf("éé"), "é".indexOf("", 5)]);
t("lidx", () => ["ab".lastIndexOf("abc"), "é".lastIndexOf("éé"), "ab".lastIndexOf("", 9), "éb".lastIndexOf("", 9)]);
t("sub", () => ["éabc".substring(1, 3), "abcé".slice(0, 1), "abc".substring(1, 2)]);
t("upper", () => ["abc".toUpperCase(), "é".toUpperCase(), "abc".toLowerCase()]);
t("repLimit", () => "a".repeat(20).replaceAll("a", () => "y".repeat(1000000)).length);
t("repLimit1", () => "a".repeat(20).replace(/a/g, () => "y".repeat(1000000)).length);
t("repThrow", () => "a".replace("a", () => { throw new Error("boom"); }));
t("rep16None", () => "éb".replace("x", () => 1));
t("rep16Tpl", () => ["éaé".replaceAll("a", "[$&]"), "éa".replace("a", "$'$`")]);
t("rep16NoneAll", () => "éb".replaceAll("x", () => 1));
t("n1", () => [Math.atan2(1), Math.pow(2), Math.atan2(1, { valueOf() { return 2; } })]);
t("lcLen", () => "a".localeCompare("b", { length: Infinity }));
t("lcLen2", () => "a".localeCompare("b", { length: 5000000000 }));
t("iterNull", () => [...String.prototype[Symbol.iterator].call(5)]);
t("simpleNull", () => String.prototype.charCodeAt.call(null, { valueOf() { return 0; } }));
t("simpleUndef", () => String.prototype.at.call(undefined, 0));
console.log(JSON.stringify(out));
