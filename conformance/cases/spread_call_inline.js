// A spread call or construction lays its arguments out as a plain call's
// and runs the same way; each line checks what the callee sees.
const out = [];
const log = (...a) => out.push(a.join(" "));
const arr = [1, 2, 3, 4, 5];

// Closures: fixed, rest and arguments, an arrow's this, a method receiver.
function f(a, b, c, ...rest) { return [a, b, c, rest.length, arguments.length].join(","); }
log("closure", f(...arr), f(...[]), f(0, ...arr, 9), f(...arr, ...arr));
const obj = { k: 7, m(...a) { return this.k + a.length; }, arrow() { return ((...a) => this.k * a.length)(...arr); } };
log("method", obj.m(...arr), obj["m"](...arr), obj.arrow());
log("iterables", f(..."xyz"), f(...new Set([4, 4, 5])), f(...new Map([[1, 2]]).keys()));

// Natives that borrow their arguments and natives that copy them.
log("native", Math.max(...arr), Math.min(...arr, -1), String.fromCharCode(...[104, 105]));
const into = [0];
into.push(...arr);
log("push", into.length, into.join(""), [].concat(...[[1], [2, 3]]).length);
const bound = f.bind(null, "b");
log("bound", bound(...arr));

// Construction: classes, natives and a function that cannot construct.
class P { constructor(...a) { this.n = a.length; this.s = a.join(""); } }
class D extends P { constructor(...a) { super(...a, "!"); } }
log("new", JSON.stringify(new P(...arr)), JSON.stringify(new D(...arr)), new Date(...[2020, 0, 2]).getDate());
try { new (() => 1)(...arr); } catch (e) { log("newarrow", e.constructor.name); }

// Callees that cannot be called, and throws from the callee.
const notf = { g: 5 };
try { notf.g(...arr); } catch (e) { log("notcallable", e.constructor.name); }
try { undefined(...arr); } catch (e) { log("undef", e.constructor.name); }
const thrower = (...a) => { throw new Error("t" + a.length); };
try { thrower(...arr); } catch (e) { log("caught", e.message); }
function deep(...a) { return deep(...a) + 1; }
try { deep(); } catch (e) { log("deep", e.constructor.name); }

// Inside a generator, an async function and a getter.
function* gen() { yield f(...arr); yield Math.max(...(yield 0)); }
const it = gen();
log("gen", it.next().value, it.next().value, it.next([3, 9]).value);
const holder = { get v() { return f(...arr); } };
log("getter", holder.v);
(async () => {
  const af = async (...a) => a.length;
  log("async", await af(...arr), await Promise.all([...arr].map((x) => af(...Array(x)))).then((r) => r.join("")));
  let sum = 0;
  for (let i = 0; i < 1000; i++) sum += f(...arr).length + Math.max(...arr);
  log("loop", sum);
  console.log(out.join("\n"));
})();
