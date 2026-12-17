// JSON.stringify of errors whose name or message is an object: the walk
// restarts on the general walk, which writes the part as the object it is,
// next to arguments objects, replacer lists, invalid dates and parse revivers.
const out = [];
const t = (f) => { try { out.push(String(f())); } catch (e) { out.push('E ' + e.constructor.name + ': ' + e.message); } };
function args() { return arguments; }
t(() => JSON.stringify(args(1, 'b', {c: 3})));
t(() => JSON.stringify(args(1, 2), ['0']));
t(() => JSON.stringify({a: args(4)}, null, 1));
t(() => Object.keys(args(5, 6)).join());
t(() => JSON.stringify({b: 1, a: 2, 3: 'x', 1: 'y'}, ['a', '1', 'z']));
t(() => JSON.stringify({}, ['a']));
t(() => JSON.stringify([{}, [], {a: {}}], ['a']));
t(() => JSON.stringify({x: {}, y: []}, null, 2));
t(() => JSON.stringify(new Date(NaN)));
t(() => JSON.stringify([new Date(NaN)]));
t(() => JSON.stringify({d: new Date(NaN)}));
t(() => JSON.stringify({a: 1, b: 'two', c: [true, null]}, (k, v) => v, '\t'));
t(() => JSON.stringify({1: 1, a: 2, 0: 3}));
t(() => JSON.stringify(Object.defineProperty({}, 'h', {value: 1, enumerable: false})));
t(() => JSON.stringify(Object.defineProperty({v: 2}, 'g', {get() { return 3; }, enumerable: true})));
t(() => JSON.stringify(Object.defineProperty([1, 2], 'x', {value: 1, enumerable: true})));
const e = new Error('m'); e.name = {toString() { return 'Q'; }}; t(() => JSON.stringify([e]));
const e2 = new Error('n'); Object.defineProperty(e2, 'message', {get() { return 'G'; }}); t(() => JSON.stringify({e2}));
t(() => JSON.stringify(new Map()));
t(() => JSON.stringify([new Set([1])]));
t(() => JSON.stringify(Object.create(null)));
const o = Object.create(null); o.z = 1; o[2] = 2; t(() => JSON.stringify(o));
t(() => JSON.parse('{"a":[1,2,{"b":null}],"c":"\\u0041"}', (k, v) => typeof v === 'number' ? v + 1 : v).a.join());
t(() => JSON.stringify(JSON.parse('{"__proto__": 1, "a": 2}')));
t(() => JSON.parse('[1,2', null));
t(() => JSON.parse('{"a":1,}'));
t(() => JSON.parse('"\\ud800"').length);
t(() => JSON.parse(' 1e400 '));
t(() => JSON.parse('-0'));
t(() => JSON.parse('{"a":1}', function (k, v) { if (k === 'a') delete this.a; return v; }).a);
t(() => JSON.parse('[1,[2,[3]]]', function (k, v) { return Array.isArray(v) ? v.length : v; }));
t(() => JSON.parse('{"x":{"y":1}}', function (k, v) { if (k === 'y') this.extra = 5; return v; }).x.extra);
const e5 = new Error('top'); e5.message = {a: 1}; t(() => JSON.stringify(e5));
const e6 = new TypeError('t'); e6.name = [1, 2]; t(() => JSON.stringify({e6}, null, 1));
const e7 = new Error('s'); e7.name = 'plain'; t(() => JSON.stringify([e7]));
class MyErr extends Error {} MyErr.prototype.name = {n: 1}; t(() => JSON.stringify(new MyErr('c')));
console.log(out.join('\n'));
