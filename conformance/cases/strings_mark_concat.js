function t(name, f) { try { var r = f(); console.log(name, typeof r === "string" ? r : JSON.stringify(r)); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
t("b1", () => Buffer.alloc(""));
t("b2", () => Buffer.alloc("é"));
t("b3", () => Buffer.from("abc").readUInt8(""));
t("m1", () => { var s = "\u{10FFFF}"; return [s + 1, 2 + s, (s + 1).length, (s + 1).codePointAt(0)]; });
t("m2", () => { var s = "a\u{10FFFF}"; var r = s + 3.5; return [r.length, [...r].length, r.codePointAt(1)]; });
t("m3", () => { var s = "\uDBFF"; return [(s + 1).length, (1 + s).charCodeAt(1)]; });
