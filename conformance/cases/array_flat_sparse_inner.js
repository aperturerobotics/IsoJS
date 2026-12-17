// limits: array=1000
const t = (name, f) => { try { console.log(name, JSON.stringify(f())) } catch (e) { console.log(name, e.name, e.message) } };
const sp = () => { const a = [1, , 2]; a[5000] = [3, [4]]; a[3000] = 5; return a };
t("flat inner sparse", () => [0, sp()].flat());
t("flat inner sparse 2", () => [0, sp()].flat(2));
t("flat inner sparse inf", () => [[sp()]].flat(Infinity));
t("flatMap inner sparse", () => [1, 2].flatMap((x) => x === 1 ? sp() : x));
t("flatMap inner sparse cap", () => [1].flatMap(() => { const a = new Array(999).fill(0); a[5000] = 1; a[6000] = 2; return a }).length);
