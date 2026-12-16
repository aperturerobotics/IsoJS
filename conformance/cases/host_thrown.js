// host: fixture
// What a host function throws, as the program catches it: a host error value
// with its cause and fields, a located error of its class at the call, a
// failure, and a thrown non-error.
const t = (f) => { try { f(); return 'none' } catch (e) { return e } }
const view = (e) => e instanceof Error
  ? [Object.getPrototypeOf(e).constructor.name, e.name, e.message, Object.keys(e), 'cause' in e, e.stack.split('\n').slice(0, 3)]
  : ['value', typeof e, e]
const out = []
const e = t(() => host.fail('error'))
out.push(view(e), e.code, e.cause.message, e.when.getTime())
const l = t(() => host.fail('located'))
out.push(view(l), l.code)
out.push(view(t(() => host.fail('located-custom'))), view(t(() => host.fail('located-syntax'))))
const f = t(() => host.fail('failure'))
out.push(view(f), String(f))
out.push(view(t(() => host.fail('failure-exec'))), view(t(() => host.fail('failure-type'))))
out.push(view(t(() => host.fail('string'))), view(t(() => host.fail('number'))), view(t(() => host.fail('object'))))
out.push(view(t(() => host.fail('marker'))), view(t(() => host.fail('bad-url'))), view(t(() => host.fail('undefined'))))
function nested() {
  return host.fail('located')
}
out.push(view(t(() => nested())))
return out
