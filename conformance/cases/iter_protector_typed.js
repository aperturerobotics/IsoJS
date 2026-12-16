const out = [];
const a = new Int16Array([1, 2]);
out.push([...Uint8Array.from(a, x => x * 2)].join());
Int16Array.prototype[Symbol.iterator] = function* () { yield 7; };
out.push([...a].join(), [...Uint8Array.from(a, x => x)].join(), [...Uint8Array.from(a)].join());
const u = new Uint8Array([3]);
Uint8Array.prototype[Symbol.iterator] = function* () { yield 9; };
out.push([...u].join(), [...Uint8Array.from(u, x => x)].join(), [...new Int8Array(u)].join());
const it = [][Symbol.iterator]();
const proto = Object.getPrototypeOf(it);
const next = proto.next;
proto.next = function () { out.push('next'); return next.call(this); };
out.push([...new Uint16Array(new Float32Array([4, 5]).values())].join());
out
