// String.raw reads every raw element through its getters before converting
// any part, then converts the parts in order, raw strings interleaved with
// substitutions, and makes text of them only after all converted.
function show(f) {
  try { console.log(f()); } catch (e) { console.log(e.constructor.name, e.message); }
}
const raw = {
  length: 3,
  get 0() { console.log("get 0"); return "a"; },
  1: { toString() { console.log("toString 1"); return "b"; } },
  get 2() { console.log("get 2"); return "c"; },
};
show(() => String.raw({ raw }, { toString() { console.log("sub 1"); return "-"; } }, 7));
show(() => String.raw({ raw: ["x", "y", "z"] }, Symbol.iterator, { toString() { console.log("sub 2"); return "+"; } }));
show(() => String.raw({ raw: { length: 2, get 0() { console.log("get first"); return "p"; }, get 1() { throw new RangeError("stop"); } } }, { toString() { console.log("never"); return "!"; } }));
show(() => String.raw({ raw: ["m", { valueOf() { return 1; }, toString() { console.log("prefers toString"); return "n"; } }] }, 0));
show(() => String.raw({ raw: "abc" }, 1, 2, 3));
