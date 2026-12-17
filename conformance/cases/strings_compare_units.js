function t(name, f) { try { var r = f(); console.log(name, typeof r === "string" ? r : JSON.stringify(r)); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
t("c1", () => ["é" < "ü", "ü" < "é", "a" < "é", "\uD800" < "\uDC00", "\u{10000}" < "￿"]);
t("c2", () => [{ toString() { return "é"; } } < "z", "é" > "e", "é" >= "é"]);
t("c3", () => ["ü", "é", "a", "\u{1F600}", "￿"].sort());
t("c4", () => [3, "é", undefined, "e", "ä"].sort());
t("e1", () => [``, `${""}`, ``.length]);
