// A patched built-in iterator next sees an array pattern bound from a literal.
const out = [];
const iterProto = Object.getPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]()));
const it = [][Symbol.iterator]();
const proto = Object.getPrototypeOf(it);
const next = proto.next;
let n = 0;
proto.next = function () {
  n++;
  return next.call(this);
};
const [a, b] = [1, 2];
out.push(a, b, n > 0);
proto.next = next;
out.push(typeof iterProto);
console.log(out.join(" "));
