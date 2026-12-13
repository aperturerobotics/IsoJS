// Writes and deletes on primitives throw psychoscript's messages.
const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } };
let u, n = null;
return [t(() => { u.x = 1 }), t(() => { n.x = 1 }), t(() => { u['y'] = 1 }), t(() => { (1)[0] = 2 }), t(() => { (1n).a = 2 }), t(() => { 'abc'[Symbol.iterator] = 2 }), t(() => { 'ab'.length = 1 }), t(() => { (1).x += 1 }), t(() => { delete 'abc'[0] }), t(() => { (true)[2] = 1 })]
