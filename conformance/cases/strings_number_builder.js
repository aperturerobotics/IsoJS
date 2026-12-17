function t(name, f) { try { var r = f(); console.log(name, typeof r === "string" ? r : JSON.stringify(r)); } catch (e) { console.log(name, "throws", e.constructor.name, e.message); } }
var long = "x".repeat(300);
t("n1", () => { var s = 1; s += long; s += "y"; s += "z"; return [s.length, s.slice(0, 3), s.slice(-3), long.length]; });
t("n2", () => { var s = 2.5; s += "é".repeat(100); s += "!"; s += "ü"; return [s.length, s.slice(-3)]; });
t("n3", () => { var s = 3; s += long; s += s; return [s.length]; });
t("n4", () => { var s = 4; s += long; s += "\uDC00"; return [s.length, s.charCodeAt(301)]; });
