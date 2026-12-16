// host: fixture
const ns = host.ns;
const out = [];
const t = (name, f) => {
  try {
    out.push([name, f()]);
  } catch (e) {
    out.push([name, 'threw', e.constructor.name, e.message]);
  }
};
t('typeof', () => [typeof ns, typeof ns.tools, typeof ns.tools.echo, typeof ns.a.b.c]);
t('call', () => ns.tools.echo(1, 'a'));
t('call computed', () => ns['tools']['echo'](2));
t('call root', () => ns(1));
t('call missing', () => ns.tools.nope(1));
t('call deep', () => ns.x.y.z());
t('keys root', () => Object.keys(ns));
t('keys tools', () => Object.keys(ns.tools));
t('keys leaf', () => Object.keys(ns.tools.echo));
t('keys bad', () => Object.keys(ns.bad));
t('keys then', () => Object.keys(ns.then));
t('for in', () => { const k = []; for (const x in ns.tools) k.push(x); return k; });
t('for in bad', () => { const k = []; for (const x in ns.bad) k.push(x); return k; });
t('then call', () => ns.then(5));
t('identity', () => [ns.tools === ns.tools, ns.tools.echo === ns.tools.echo, ns === host.ns]);
t('number key', () => ns[0]);
t('symbol key', () => ns[Symbol.iterator]);
t('assign', () => { ns.tools = 1; return 'ok'; });
t('assign number', () => { ns[1] = 1; return 'ok'; });
t('assign elem', () => { ns.tools['x'] = 1; return 'ok'; });
t('delete', () => delete ns.tools);
t('in', () => 'tools' in ns);
t('instanceof', () => ({}) instanceof ns);
t('instanceof left', () => ns instanceof Object);
t('instanceof fn', () => ns instanceof Function);
t('String', () => String(ns.tools));
t('concat', () => '' + ns.tools);
t('template', () => `${ns.tools}`);
t('JSON', () => JSON.stringify(ns));
t('JSON nested', () => JSON.stringify({ a: ns.tools }));
t('entries', () => Object.entries(ns.tools));
t('values', () => Object.values(ns));
t('assign from', () => Object.assign({}, ns));
t('spread', () => ({ ...ns.tools }));
t('array spread', () => [...ns]);
t('equal', () => [ns.tools == ns.tools, ns.tools == 'x', ns == null]);
t('number', () => +ns.tools);
t('call method', () => ns.tools.echo.call(null, 3));
t('apply', () => ns.tools.echo.apply(null, [4]));
t('bind', () => ns.tools.echo.bind(null, 5)(6));
t('name', () => [ns.tools.echo.name, ns.tools.echo.length]);
t('proto', () => Object.getPrototypeOf(ns.tools) === Function.prototype);
t('to host', () => host.show(ns.tools));
t('to host takes', () => host.takes(ns.tools.echo));
t('new', () => new ns.tools.echo(1));
t('thenable', () => typeof ns.tools.thenable({ a: 1 }).then);
t('optional', () => ns?.tools?.echo?.(7));
t('Array.isArray', () => Array.isArray(ns));
t('hasOwn', () => Object.hasOwn(ns, 'tools'));
t('getOwnPropertyNames', () => Object.getOwnPropertyNames(ns));
t('keys len', () => Object.keys(ns).length);
console.log(JSON.stringify(out, null, 1));
console.log(ns, ns.tools, [ns.tools.echo]);
(async () => {
  console.log(await ns.tools.later(1, 2));
  console.log(await ns.tools.thenable({ b: 2 }));
  try { await ns.tools.later(Symbol()); } catch (e) { console.log(e.message); }
  console.log(await Promise.resolve(ns).then((v) => typeof v));
  const r = await (async () => ns)();
  console.log(typeof r, r === ns);
})();
