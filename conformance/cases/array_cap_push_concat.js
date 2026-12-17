// limits: array=1000
const t = (name, f) => { try { const r = f(); console.log(name, "ok", typeof r === "object" && r !== null && "length" in r ? r.length : r) } catch (e) { console.log(name, e.name, e.message) } };
t("push2", () => { const a = new Array(999).fill(0); a.push(1, 2); return a });
t("pushcall", () => { const a = new Array(1000).fill(0); Array.prototype.push.call(a, 1); return a });
t("pushapply", () => { const a = new Array(1000).fill(0); a.push.apply(a, [1]); return a });
const fz = Object.freeze([1, 2]);
t("concat frozen", () => [0].concat(fz, 3, [4, 5]));
t("concat frozen this", () => fz.concat([4], 5));
t("concat frozen big", () => new Array(600).fill(0).concat(Object.freeze(new Array(600).fill(1))));
t("concat frozen big2", () => Object.freeze(new Array(600).fill(1)).concat(new Array(300).fill(0), new Array(300).fill(0)));
t("concat frozen big3", () => Object.freeze(new Array(600).fill(1)).concat(1, new Array(500).fill(0)));
const sp = []; sp[5] = 1;
t("concat sparse", () => Object.freeze([1]).concat(sp, 2));
