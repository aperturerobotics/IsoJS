// A built-in that reads several getters ahead reads them in order; a getter
// that turns a later one into a data property leaves that one read as data.
const out = [];
const t = (f) => { try { out.push(String(f())); } catch (e) { out.push('E ' + e.constructor.name + ': ' + e.message); } };
t(() => {
  const desc = {
    get enumerable() { out.push('enumerable'); Object.defineProperty(desc, 'configurable', {value: true}); return true; },
    get configurable() { out.push('configurable getter'); return false; },
    value: 1,
  };
  const o = Object.defineProperty({}, 'x', desc);
  return JSON.stringify(Object.getOwnPropertyDescriptor(o, 'x'));
});
t(() => {
  const desc = {
    get enumerable() { out.push('e'); delete desc.writable; return false; },
    get writable() { out.push('w getter'); return true; },
    value: 2,
  };
  const o = Object.defineProperty({}, 'y', desc);
  return JSON.stringify(Object.getOwnPropertyDescriptor(o, 'y'));
});
t(() => {
  const props = {a: {get value() { out.push('va'); props.b.enumerable = true; return 1; }}, b: {get value() { out.push('vb'); return 2; }}};
  const o = Object.defineProperties({}, props);
  return JSON.stringify(Object.getOwnPropertyDescriptors(o));
});
console.log(out.join('\n'));
