// host: fixture
// What from_host refuses, located at the call: a function marker, a namespace,
// a value deeper than the limit, a bad leaf inside a nested value.
const t = (f) => { try { return f() } catch (e) { return [e.name, e.message, e.stack.split('\n').slice(0, 2)] } }
return [
  t(() => host.value('marker')),
  t(() => host.value('nested-marker')),
  t(() => host.value('namespace')),
  t(() => host.value('deep')),
  t(() => host.value('deep-object')),
  t(() => host.value('nested')),
]
