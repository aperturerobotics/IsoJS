// The internal walk lists a shaped object's keys and skips symbol and
// non-enumerable ones; the native walk does the same on its own path.
const out = [];
const t = (f) => { try { out.push(String(f())); } catch (e) { out.push('E ' + e.constructor.name + ': ' + e.message); } };
const id = (k, v) => v;
t(() => JSON.stringify({a: 1, [Symbol.iterator]: 2, b: 3}, id));
t(() => JSON.stringify({[Symbol.iterator]: 2, a: 1, b: 3}, id, 1));
t(() => JSON.stringify(Object.defineProperty({a: 1, b: 3}, 'c', {value: 4, enumerable: false}), id));
t(() => JSON.stringify(Object.defineProperty({a: 1, b: 3}, 'a', {enumerable: false}), id));
t(() => JSON.stringify(Object.defineProperty({a: 1, b: 3}, 'a', {enumerable: false})));
t(() => JSON.stringify({[Symbol.iterator]: 1, [Symbol.asyncIterator]: 2}, id));
t(() => JSON.stringify(Object.defineProperties({}, {p: {value: 1}, q: {value: 2}}), id));
t(() => JSON.stringify([{x: 1, [Symbol.toStringTag]: 'T', y: 2}], id));
console.log(out.join('\n'));
