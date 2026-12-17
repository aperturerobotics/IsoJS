// limits: array=1000
const t = (name, f) => { try { console.log(name, JSON.stringify(f())) } catch (e) { console.log(name, e.name, e.message) } };
t("flatMap scalar at cap", () => new Array(1000).fill(0).flatMap((x, i) => i === 0 ? [1, 2] : x).length);
t("sealed fill empty range", () => Object.seal([1, 2]).fill(0, 2));
t("sealed fill reversed range", () => Object.seal([1, 2]).fill(0, 1, 0));
t("sort big repeat", () => String([3n, "a", 3n, 1].sort()));
