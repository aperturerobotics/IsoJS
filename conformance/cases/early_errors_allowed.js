var await = 1;
function f() { return 2; }
let p;
({ __proto__: p, __proto__: p } = { __proto__: null });
class Base { toString() { return "b"; } }
class A extends Base {
  constructor() { super(); this.t = 1; }
  n() { return new.target; }
  static ['constructor']() { return 'sc'; }
  get constructor2() { return 3; }
  m() { return typeof super.toString; }
}
const o = { get x() { return 4; }, set x(v) {}, __proto__: null, ['__proto__']: 5 };
a: { b: { break a; } }
a: { break a; }
let s = 0;
for (const [k, v] of [[1, 2]]) s += k + v;
const { q, ...rest } = { q: 1, r: 2 };
return [f(), p, new A().t, A.constructor(), new A().m(), o.x, Object.keys(o).join(), s, rest.r];
