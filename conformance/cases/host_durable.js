// host: fixture
const d = host.durable;
console.log(typeof d, d.name, d.length, d.kind, Object.keys(d));
const p = d(1, 'a');
console.log(p instanceof Promise);
(async () => {
  console.log(JSON.stringify(await p));
  console.log(JSON.stringify(await d()));
  try {
    await d('fail', 2);
  } catch (e) {
    console.log(typeof e, e);
  }
  try {
    await d(Symbol.iterator);
  } catch (e) {
    console.log(e.constructor.name, e.message);
  }
  console.log(JSON.stringify(await host.ns.tools.durable({ x: [1, 2] })));
  console.log(typeof host.ns.tools.durable, Object.keys(host.ns.tools));
  const order = [];
  const a = d('first').then(() => order.push('durable'));
  const b = host.later('second').then(() => order.push('later'));
  await Promise.all([a, b]);
  console.log(order.join(','));
  const made = host.value('durable');
  console.log(typeof made, made.name, made.kind);
  try {
    console.log(host.takes(made));
  } catch (e) {
    console.log(e.constructor.name, e.message);
  }
  console.log(host.takes(host.value('functions').f));
  console.log(JSON.stringify(await made('x')));
})();
