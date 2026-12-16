// host: fixture
// What to_host refuses, located at the call: a symbol, a BigInt, a function, a
// promise, a generator, an iterator and a value deeper than
// the limit, each in its argument's place.
const t = (f) => { try { return f() } catch (e) { return [e.name, e.message, e.stack.split('\n').slice(0, 2)] } }
let deep = 0
for (let i = 0; i < 40; i++) deep = [deep]
let ok = 0
for (let i = 0; i < 32; i++) ok = [ok]
function* gen() {}
return [
  t(() => host.echo(Symbol.iterator)),
  t(() => host.echo(1, { a: [10n] })),
  t(() => host.echo(1, 2, () => 1)),
  t(() => host.echo(Math.max)),
  t(() => host.echo(class {})),
  t(() => host.echo(Promise.resolve(1))),
  t(() => host.echo(gen())),
  t(() => host.echo([1].values())),
  t(() => host.echo(new Map().entries())),
  t(() => host.echo(deep)),
  t(() => host.echo(ok).length),
  t(() => host.echo(new WeakMap())),
  t(() => host.echo(Object(Symbol.iterator))),
  t(() => host.echo({ get x() { throw new RangeError('getter') } })),
]
