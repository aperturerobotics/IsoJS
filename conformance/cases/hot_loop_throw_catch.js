// Hot loops whose bodies hold a guarded throw or a catch block, which run
// only on a rare path; every value must match a loop without them.
let s = 0;
for (let i = 0; i < 20000; i++) {
  try {
    if (i % 100 === 0) throw new Error("x" + i);
    s += i & 7;
  } catch (e) {
    s += e.message.length;
  }
}
console.log("trycatch", s);

let t = 0, caught = 0;
for (let i = 0; i < 5000; i++) {
  try {
    t += i;
    if (i % 997 === 3) throw i;
    t -= 1;
  } catch (e) {
    caught += e;
    t *= 2;
    t %= 1000003;
  }
}
console.log("state", t, caught);

function check(n) {
  let acc = 0;
  for (let i = 0; i < n; i++) {
    if (i > 2500) throw new RangeError("too far " + i + " " + acc);
    acc += i % 3;
  }
  return acc;
}
console.log("ok", check(2000));
try { check(4000); } catch (e) { console.log("thrown", e.name, e.message); }

let fin = 0, order = [];
for (let i = 0; i < 300; i++) {
  try {
    try {
      if (i % 150 === 149) throw "inner" + i;
      fin += 1;
    } catch (e) {
      order.push(e);
      if (i === 299) throw "outer" + i;
    } finally {
      fin += 10;
    }
  } catch (e) {
    order.push(e);
  }
}
console.log("nested", fin, order.join(","));

let w = 0, i = 0;
while (i < 3000) {
  i++;
  try {
    if (i === 1500) { w = -w; throw null; }
    w += 2;
  } catch (e) {
    w = String(e).length + w;
    continue;
  }
  w -= 1;
}
console.log("while", w, i);

let lab = 0;
outer: for (let a = 0; a < 50; a++) {
  for (let b = 0; b < 50; b++) {
    try {
      if (b === 7 && a % 5 === 0) throw a;
      lab += b;
    } catch (e) {
      lab += 1000;
      continue outer;
    }
  }
}
console.log("labeled", lab);

let cond = 0;
for (let k = 0; k < 4000; k++) {
  try {
    if (k % 2) { if (k % 1001 === 0) throw k; cond += 3; } else cond -= 1;
  } catch (e) {
    cond = -cond;
  }
}
console.log("branchy", cond);
