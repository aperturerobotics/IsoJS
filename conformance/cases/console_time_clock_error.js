// clock: now=error zones=UTC:0
// console.time reads the run's clock, so a failing clock throws there;
// timeEnd and timeLog of an unknown label warn before any read.
const r = [];
const t = (name, f) => { try { f(); r.push(name + " ok"); } catch (e) { r.push(name + " " + e.constructor.name + " " + e.message); } };
t("time", () => console.time("a"));
t("timeEnd", () => console.timeEnd("a"));
t("timeLog", () => console.timeLog("b"));
console.log(r.join("\n"));
