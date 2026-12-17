function t(name, f) { try { var r = f(); console.log(name, typeof r === "string" ? r : JSON.stringify(r)); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
function d(s) { return [s.length, [...s].map(c => c.codePointAt(0))]; }
t("u1", () => d("\u{10FFFF}a"));
t("u2", () => d(String.fromCodePoint(0x10FFFF, 97)));
t("u3", () => d(JSON.parse('"\\udbff\\udfffa"')));
t("u4", () => d(decodeURIComponent("%F4%8F%BF%BFa")));
t("u5", () => d(new TextDecoder().decode(new Uint8Array([0xF4, 0x8F, 0xBF, 0xBF, 0x61]))));
t("u6", () => d(Buffer.from([0xF4, 0x8F, 0xBF, 0xBF, 0x61]).toString()));
t("u7", () => d("\u{10FFFF}A".toLowerCase()));
t("u8", () => d("x\u{10FFFF}a".replace("x", "")));
t("u9", () => d(atob(btoa("a")) + "\u{10FFFF}" + "b"));
t("u10", () => d("\u{10FFFF}a".normalize("NFD")));
t("u11", () => d(["\u{10FFFF}", "a"].join("")));
t("u12", () => d(`${"\u{10FFFF}"}a`));
t("u13", () => d("􏿿a".split("").join("")));
t("u14", () => d(Buffer.from("\u{10FFFF}a").toString("utf8")));
t("u15", () => d(String(Symbol("\u{10FFFF}a").description)));
t("u16", () => d(/(.)(a)/u.exec("\u{10FFFF}a")[0]));
