"use strict";
// Reads of an arguments object's items and length in hot loops, after
// each way the items and length can change.
function sum() {
  let s = 0;
  for (let i = 0; i < arguments.length; i++) s += arguments[i];
  return s;
}
let t = 0;
for (let i = 0; i < 2000; i++) t += sum(i, 1, 2, 3);
console.log("sum", t);

function reads() {
  const out = [];
  for (let k = 0; k < 2; k++) {
    for (const i of [-1, 0, 0.5, 1, 2, 3, 4, 7, 1e10, NaN]) out.push(String(arguments[i]));
    out.push(String(arguments.length));
  }
  return out.join(",");
}
console.log("reads", reads(10, 20, 30));
console.log("reads none", reads());

Object.prototype[3] = "proto3";
Object.prototype[1] = "proto1";
console.log("proto", reads(10, 20));
function holes() {
  delete arguments[1];
  const out = [];
  for (let k = 0; k < 2; k++) {
    for (let i = 0; i < 4; i++) out.push(String(arguments[i]));
  }
  return out.join(",") + " " + arguments.length;
}
console.log("holes", holes("a", "b", "c", "d"));
delete Object.prototype[1];
delete Object.prototype[3];

function defined() {
  Object.defineProperty(arguments, 0, { get() { return "getter"; } });
  Object.defineProperty(arguments, 1, { value: "data", writable: false });
  Object.defineProperty(arguments, 2, { value: "hidden", enumerable: false });
  const out = [];
  for (let k = 0; k < 2; k++) {
    for (let i = 0; i < 4; i++) out.push(String(arguments[i]));
  }
  return out.join(",") + " " + Object.keys(arguments).sort().join("|");
}
console.log("defined", defined(1, 2, 3, 4));

function writes() {
  for (let i = 0; i < arguments.length; i++) arguments[i] = arguments[i] * 2;
  arguments[7] = "far";
  const out = [];
  for (let i = 0; i < 9; i++) out.push(String(arguments[i]));
  return out.join(",") + " " + arguments.length;
}
console.log("writes", writes(1, 2, 3));

function lengths(mode) {
  if (mode === 1) arguments.length = 9;
  if (mode === 2) delete arguments.length;
  if (mode === 3) Object.defineProperty(arguments, "length", { get() { return 42; } });
  if (mode === 4) { delete arguments.length; arguments.length = "late"; }
  if (mode === 5) Object.defineProperty(arguments, "length", { value: 5, enumerable: true });
  const out = [];
  for (let k = 0; k < 3; k++) out.push(String(arguments.length));
  return out.join(",");
}
for (let m = 0; m < 6; m++) console.log("length", m, lengths(m, "x"));

function inner() { return arguments; }
const saved = inner(5, 6);
let acc = 0;
for (let i = 0; i < 100; i++) acc += saved[0] + saved[1] + saved.length;
console.log("saved", acc, String(saved[2]));

function spread() {
  const out = [];
  for (let i = 0; i < arguments.length; i++) out.push(typeof arguments[i]);
  return out.join(",") + " " + [...arguments].length;
}
console.log("spread", spread(1, "s", null, undefined, {}, [], 2n));
