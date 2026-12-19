// Array destructuring assignment from an array literal into member targets
// keeps the generic order: each target's object and key evaluate, then it
// stores, in pattern order, after every element of the literal.
const log = [];
function t(name, v) { log.push(name); return v; }

const arr = [10, 20, 30, 40];
for (let i = 0; i < 3; i++) {
  [arr[i], arr[i + 1]] = [arr[i + 1], arr[i]];
}
log.push("swapped " + arr.join(","));

const o = {
  set a(v) { log.push("set a " + v); },
  set b(v) { log.push("set b " + v); },
};
[t("obj1", o)[t("key1", "a")], t("obj2", o)[t("key2", "b")]] = [t("v1", 1), t("v2", 2)];

const keyObj = { toString() { log.push("toString"); return "a"; } };
[o[keyObj], o.b] = [3, 4];

let n = 0;
const p = {};
[p.x, n, , p.y] = [5, 6, 7, 8, 9];
log.push("p " + p.x + " " + p.y + " n " + n);
[p.x, p.y, p.z] = [1];
log.push("short " + p.x + " " + p.y + " " + p.z);

const thrower = {
  set first(v) { log.push("first " + v); },
  set second(v) { throw new Error("second " + v); },
  set third(v) { log.push("third " + v); },
};
try {
  [thrower.first, thrower.second, thrower.third] = [1, 2, 3];
} catch (e) {
  log.push("caught " + e.message);
}

try {
  let u;
  [p.q, u.r] = [1, 2];
} catch (e) {
  log.push("nullish " + (e instanceof TypeError) + " q " + p.q);
}

const frozen = Object.freeze({ k: 1 });
(function () {
  "use strict";
  try {
    [p.s, frozen.k] = [7, 8];
  } catch (e) {
    log.push("frozen " + (e instanceof TypeError) + " s " + p.s);
  }
})();

class Pt {
  constructor(x, y) { [this.x, this.y] = [y, x]; }
  flip() { [this.x, this.y] = [this.y, this.x]; return this; }
}
const pt = new Pt(1, 2).flip();
log.push("pt " + pt.x + " " + pt.y);

const m = [[1, 2], [3, 4]];
[m[0][1], m[1][0]] = [m[1][0], m[0][1]];
log.push("m " + JSON.stringify(m));

let a = 1;
const box = { v: 2 };
[a, box.v] = [box.v, a];
log.push("mixed " + a + " " + box.v);

const r = ([p.w, p.v] = [11, 12]);
log.push("value " + JSON.stringify(r));

console.log(log.join("\n"));
