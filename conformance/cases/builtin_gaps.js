// Builtins and options no other case reached: Math.exp, Number constants,
// number format styles, emoji property sets, zone names and collations.
const out = [];
const t = (i, f) => { try { const v = f(); out.push([i, v === undefined ? "undef" : v]); } catch (e) { out.push([i, e.name, e.message]); } };
t("exp", () => [Math.exp(0), Math.exp(1), Math.exp(-Infinity), Math.exp(709.8), Math.exp(-745.2), Math.exp(1e-10)]);
t("num consts", () => [Number.MAX_VALUE, Number.MIN_SAFE_INTEGER, Number.NEGATIVE_INFINITY, Number.POSITIVE_INFINITY, Number.MIN_VALUE, Number.EPSILON]);
for (const u of ["celsius", "petabyte", "kilometer-per-hour"]) {
  t("unit " + u, () => [1234.5.toLocaleString("en", { style: "unit", unit: u }), (1).toLocaleString("en", { style: "unit", unit: u, unitDisplay: "long" }), (3).toLocaleString("de", { style: "unit", unit: u, unitDisplay: "narrow" })]);
}
t("compact", () => [1234567, 999, 1e12, -45678].flatMap((n) => ["short", "long"].map((d) => n.toLocaleString("en", { notation: "compact", compactDisplay: d }))));
t("compact fr", () => (1234567).toLocaleString("fr", { notation: "compact", compactDisplay: "long" }));
t("currency display", () => ["symbol", "narrowSymbol", "code", "name"].map((d) => (-12.5).toLocaleString("en", { style: "currency", currency: "CAD", currencyDisplay: d })));
t("currency sign", () => ["standard", "accounting"].map((s) => (-12.5).toLocaleString("en", { style: "currency", currency: "USD", currencySign: s })));
t("bad unit", () => (1).toLocaleString("en", { style: "unit", unit: "parsec" }));
t("unit missing", () => (1).toLocaleString("en", { style: "unit" }));
t("bad currencyDisplay", () => (1).toLocaleString("en", { style: "currency", currency: "USD", currencyDisplay: "x" }));
t("emoji sets", () => ["Basic_Emoji", "Emoji_Keycap_Sequence", "RGI_Emoji_Flag_Sequence", "RGI_Emoji_Modifier_Sequence", "RGI_Emoji_Tag_Sequence", "RGI_Emoji_ZWJ_Sequence", "RGI_Emoji"].map((p) => { try { return new RegExp(`^\\p{${p}}$`, "v").test("\u{1F1FA}\u{1F1F8}"); } catch (e) { return e.message; } }));
t("emoji u flag", () => { try { return new RegExp("\\p{RGI_Emoji}", "u").test("x"); } catch (e) { return [e.name, e.message]; } });
t("flags all", () => new RegExp("a", "dgimsuy").flags);
t("flags v", () => new RegExp("a", "dgimsvy").flags);
t("tz abbrevs", () => ["PST", "PDT", "EST", "EDT", "CST", "CDT", "MST", "MDT", "GMT", "UT", "UTC", "Z"].map((z) => Date.parse("Jan 2 2020 10:00 " + z)));
t("tz names", () => ["UCT", "Zulu", "Etc/GMT+5", "GMT0"].map((z) => { try { return new Date(0).toLocaleString("en", { timeZone: z }); } catch (e) { return e.message; } }));
t("collations", () => ["phonetic", "pinyin", "zhuyin", "unihan", "searchjl", "dict", "compat", "emoji", "stroke"].map((c) => { try { return ["阿", "安", "b"].sort((a, b) => a.localeCompare(b, "zh-u-co-" + c)).join(""); } catch (e) { return e.message; } }));
t("buffer type", () => typeof Buffer);
t("month names", () => [0, 4, 8, 11].map((m) => new Date(2020, m, 1).toLocaleDateString("en", { month: "long", weekday: "long" })));
t("parse names", () => ["2 january 2020", "Wednesday, May 6 2020", "sep 9 2020", "Sept 9 2020", "december 25, 2020 tuesday"].map((s) => Date.parse(s + " GMT")));
console.log(JSON.stringify(out));
