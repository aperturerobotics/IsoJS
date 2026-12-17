// Array patterns over plain arrays step the array in place; each case
// checks a behavior the iterator protocol fixes.
const out = [];

// Holes read undefined, and a default fills them.
const [h0, h1 = "d", h2] = [1, , 3];
out.push(String(h0), h1, String(h2));

// A sparse array's far elements and its holes below the length.
const sp = [];
sp[5] = "five";
sp[100000] = "far";
const [s0, , , , , s5] = sp;
out.push(String(s0), s5);
const [...sr] = [, "x", , "y"];
out.push(sr.length, String(sr[0]), sr[1], String(sr[2]), sr[3]);

// A default that pushes extends the walk; one that shrinks ends it.
const grow = [undefined];
const [g0 = grow.push("g"), g1] = grow;
out.push(g0, g1);
const shrink = [undefined, "b", "c"];
const [k0 = (shrink.length = 1), k1, k2] = shrink;
out.push(k0, String(k1), String(k2));

// Rest after elements, rest past the end, and rest of an empty array.
const [r0, ...rr] = [1, 2, 3];
out.push(r0, rr.join("|"));
const [q0, q1, ...qr] = [1];
out.push(q0, String(q1), qr.length);
const [...er] = [];
out.push(er.length);

// Nested patterns and assignment patterns.
let a, b, c;
[a, [b, c = "cd"]] = [1, [2]];
out.push(a, b, c);
[a, b] = [b, a];
out.push(a, b);

// A throwing default leaves nothing to close and propagates.
try {
  const [t0 = (() => { throw new Error("boom"); })()] = [];
} catch (e) {
  out.push(e.message);
}

// A generator returned while suspended inside a pattern's default.
function* gen() {
  const [x = yield "inside", y] = [undefined, "y"];
  out.push("not reached " + x + y);
}
const it = gen();
out.push(it.next().value);
out.push(JSON.stringify(it.return("done")));

// An own Symbol.iterator on the array is called.
const own = [1, 2];
own[Symbol.iterator] = function* () { yield "own"; };
const [o0, o1] = own;
out.push(o0, String(o1));

// A replaced array iterator next is called.
const ArrayIterProto = Object.getPrototypeOf([][Symbol.iterator]());
const savedNext = ArrayIterProto.next;
let nextCalls = 0;
ArrayIterProto.next = function () {
  nextCalls++;
  return savedNext.call(this);
};
const [n0, n1] = [7, 8];
out.push(n0, n1, nextCalls);
ArrayIterProto.next = savedNext;

// A replaced Array.prototype[Symbol.iterator] is called.
const savedIter = Array.prototype[Symbol.iterator];
let iterCalls = 0;
Array.prototype[Symbol.iterator] = function () {
  iterCalls++;
  return savedIter.call(this);
};
const [i0, ...ir] = [4, 5, 6];
out.push(i0, ir.join("|"), iterCalls);
Array.prototype[Symbol.iterator] = savedIter;

// Typed arrays, strings and arguments take the iterator path.
const [u0, u1] = new Uint8Array([9, 10]);
const [c0, c1] = "hi";
function args() {
  const [x, y] = arguments;
  return x + y;
}
out.push(u0, u1, c0, c1, args(3, 4));

// A loop of pairs, the common shape.
let sum = 0;
for (const pair of [[1, 2], [3, 4], [5, 6]]) {
  const [x, y] = pair;
  sum += x * y;
}
for (const [k, v] of Object.entries({ a: 1, b: 2 })) {
  sum += k.length + v;
}
out.push(sum);

console.log(out.join(","));
