// An array write to a hole or a new index runs a setter that the program put
// on Object.prototype (ops.rs 1086).
try { Object.defineProperty(Object.prototype, '3', { set(v) { console.log('op set', v); }, configurable: true }); console.log('defined'); } catch (e) { console.log(String(e)); }
const a = [0];
a[3] = 9;
console.log(a.length, String(a[3]));
const b = [1, , 3];
b[1] = 7;
console.log(b.join());
const c = [1, 2, 3];
c.length = 1; console.log(c.length, c.join());
c.length = 5; console.log(c.length, String(c));
console.log(Object.prototype.toString.call([].values()), Object.prototype.toString.call(new Map().keys()), Object.prototype.toString.call('x'[Symbol.iterator]()));
Object.defineProperty(Object.prototype, '2', { set(v) { console.log('two set', v); }, configurable: true });
function local() { const x = [0, 1]; for (let i = 0; i < 4; i++) x[i] = i * 10; return x; }
console.log(String(local()));
const y = [5, 6];
y.push(7);
console.log(y.length, String(y[2]));
const z = [];
[z[0], z[1], z[2]] = ['p', 'q', 'r'];
console.log(z.length);
const w = [0, 1, 2, 3];
w.length = 2; w[2] = 'again';
console.log(w.length);
const u = [9, 9, 9];
console.log(u[2], u.length);
function far() { const x = [0]; for (let i = 0; i < 3; i++) x[i * 2 + 1] = 'f' + i; return x.length; }
console.log(far());
const v2 = [1];
v2[2] = { kept: 1 };
console.log(v2.length, typeof v2[2]);
