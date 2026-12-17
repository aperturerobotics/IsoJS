// limits: array=1000
const t = (name, f) => { try { const r = f(); console.log(name, "ok", typeof r === "object" && r !== null && "length" in r ? r.length : r) } catch (e) { console.log(name, e.name, e.message) } };
let steps = 0, closed = false;
function* g(n) { try { for (let i = 0; i < n; i++) { steps++; yield i; } } finally { closed = true; } }
t("gen spread", () => [1, 2, ...g(2000)]);
console.log(steps, closed);
steps = 0; closed = false;
t("gen spread ok", () => [1, ...g(999)]);
console.log(steps, closed);
t("spread at cap", () => [...new Array(1000).fill(0)]);
t("spread over by one", () => [0, ...new Array(1000).fill(0)]);
t("flatMap", () => new Array(600).fill(0).flatMap((x) => [x, x]));
t("flatMap flat", () => new Array(1001).fill(0).flatMap((x) => x));
t("flatMap ok", () => new Array(500).fill(0).flatMap((x) => [x, x]));
t("toSpliced", () => new Array(1000).fill(0).toSpliced(0, 0, 1));
t("toSpliced ok", () => new Array(1000).fill(0).toSpliced(0, 1, 1));
t("split limit", () => "a,".repeat(1200).split(",", 500));
t("split cap", () => "a,".repeat(999).split(","));
t("split cap over", () => "a,".repeat(1000).split(","));
t("split empty", () => "a".repeat(1001).split(""));
t("split empty limit", () => "a".repeat(1001).split("", 1000));
t("split multi", () => "ab".repeat(1001).split("b"));
t("split re", () => "a,".repeat(1200).split(/,/));
t("split sur", () => "\ud800,".repeat(1200).split(","));
t("call spread", () => Math.max(...new Array(1001).fill(1)));
t("concat", () => [].concat(new Array(1001).fill(0)));
t("of", () => Array.of(...new Array(999).fill(0), 1, 2));
t("flat deep", () => [[[new Array(1001).fill(0)]]].flat(Infinity));
