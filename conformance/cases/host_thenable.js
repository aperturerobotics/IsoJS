// host: fixture
const r = host.thenable({ a: 1, b: [2] });
console.log(Object.keys(r), r.a, typeof r.then, Object.getOwnPropertyNames(Object.getPrototypeOf(r)));
console.log(Object.getPrototypeOf(Object.getPrototypeOf(r)) === Object.prototype, r instanceof Promise);
console.log(r.then.name, r.then.length, r.catch.length, r.finally.length);
console.log(host.thenable(5), host.thenable([1]).then, host.thenable(null));
const order = [];
(async () => {
  const v = await host.thenable({ x: 1 });
  order.push(['await', v === r, Object.getPrototypeOf(v) === Object.prototype, v]);
  const t = r.then((x) => { order.push(['then', x !== r, x]); return 2; });
  console.log(t instanceof Promise);
  order.push(['then result', await t]);
  order.push(['catch', await r.catch(() => 3)]);
  order.push(['finally', await r.finally(() => { order.push('cleanup'); })]);
  order.push(['finally no fn', await r.finally(4)]);
  order.push(['then no fn', await r.then()]);
  const saved = Promise.prototype.then;
  Promise.prototype.then = function () { throw new Error('patched'); };
  try {
    order.push(['patched', typeof r.then(() => 1)]);
  } catch (e) {
    order.push(['patched threw', e.message]);
  }
  Promise.prototype.then = saved;
  order.push(['two', Object.getPrototypeOf(host.thenable({})) === Object.getPrototypeOf(r)]);
  r.extra = 9;
  order.push(['copy', await r]);
  try { r.then.call(1); } catch (e) { order.push(['bad this', e.constructor.name, e.message]); }
  console.log(JSON.stringify(order));
})();
