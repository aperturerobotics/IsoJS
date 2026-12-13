const out = [];
const tries = [
  () => new String('ab'),
  () => { const S = String; return new S('x'); },
  () => new Boolean(true),
  () => { const B = Boolean; return new B(1); },
  () => new BigInt(1),
  () => { const f = BigInt; return new f(1); },
  () => { const S = Symbol; return new S(); },
  () => new Array.fromAsync([]),
  () => Boolean.prototype.toString.call(1),
  () => Boolean.prototype.valueOf.call({}),
  () => { class X extends Boolean {} return new X(); },
];
for (const f of tries) {
  try { out.push(f()); } catch (e) { out.push(e.name + ': ' + e.message); }
}
out.push([Boolean(), Boolean('a'), Boolean.length, String(1), BigInt(5) === 5n]);
out.push([Boolean.prototype === Object.getPrototypeOf(true), Boolean.prototype.constructor === Boolean]);
out.push([Object.getOwnPropertyNames(Boolean.prototype), Object.getOwnPropertyNames(Boolean).sort()]);
out.push([true.toString(), false.valueOf(), `${true}`]);
return out;
