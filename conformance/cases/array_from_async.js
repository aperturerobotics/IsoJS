const out = [];
out.push(Array.fromAsync.length, Array.fromAsync.name, Object.prototype.toString.call(Array.fromAsync));
out.push(await Array.fromAsync([1, Promise.resolve(2), 3]));
out.push(await Array.fromAsync({ length: 2, 0: Promise.resolve('a'), 1: 'b' }));
out.push(await Array.fromAsync([1, 2], function (x, i) { return x * 10 + i + this.k; }, { k: 100 }));
async function* g() { yield 1; yield 2; }
out.push(await Array.fromAsync(g(), async (x) => x + 1));
out.push(await Array.fromAsync('ab'), await Array.fromAsync(5));
out.push(await Array.fromAsync(null).catch((e) => e.constructor.name + ': ' + e.message));
out.push(await Array.fromAsync([1], 5).catch((e) => e.message));
out.push(await Array.fromAsync([Promise.reject(new Error('r'))]).catch((e) => e.message));
const order = [];
const p = Array.fromAsync([1]).then(() => order.push('a'));
Promise.resolve().then(() => order.push('b')).then(() => order.push('c')).then(() => order.push('d'));
await p;
out.push(order, Object.getOwnPropertyNames(Array));
return out;
