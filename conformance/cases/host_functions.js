// host: fixture
// Host functions as the program holds them: the globals' names and lengths, a
// function from a result named by where it is or by its own name, its own
// properties, and calls of it.
const fns = host.value('functions')
const shape = (f) => [typeof f, f.name, f.length, Object.keys(f), String(f).includes('native code')]
return [
  shape(host.echo), shape(host.show), shape(fns.f), shape(fns.g), shape(fns['']),
  fns.g.k, fns.g.inner, fns.f(1, 'a'), fns.g.call(null, 2),
  Object.keys(host).sort(), typeof host,
  (() => { try { return new host.echo() } catch (e) { return [e.name, e.message] } })(),
  host.echo.apply(null, [1, 2]),
  [1, 2].map(host.echo),
]
