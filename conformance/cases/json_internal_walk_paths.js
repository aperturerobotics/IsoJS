// JSON.stringify on the internal walk: replacer lists with program toJSON and
// getters, throwing toJSON, getters and replacers, output past the string
// limit, values that write nothing, cycles through getters and odd kinds.
const out = [];
const t = (f) => { try { out.push(String(f())); } catch (e) { out.push('E ' + e.constructor.name + ': ' + e.message); } };
t(() => JSON.stringify({a: {toJSON() { return {x: 1, y: 2}; }}, b: 2, x: 3}, ['a', 'x']));
t(() => JSON.stringify([{get g() { return 1; }, h: 2, g2: 3}], ['g', 'g2']));
t(() => JSON.stringify({toJSON() { throw new Error('boom'); }}));
t(() => JSON.stringify([1, {toJSON() { throw new TypeError('inner'); }}]));
t(() => JSON.stringify({get a() { throw new RangeError('getter'); }}));
const big = 'y'.repeat(1 << 20);
t(() => JSON.stringify({get a() { return Array(600).fill(big); }}).length);
t(() => JSON.stringify([{toJSON() { return big; }}, Array(600).fill(big)]).length);
t(() => JSON.stringify({get a() { return {u: undefined, f() {}, s: 'k'}; }, b: [undefined, function () {}]}));
t(() => JSON.stringify({get a() { return undefined; }, b: 1}));
t(() => JSON.stringify({o: {toJSON() { return undefined; }}, p: 2}));
t(() => JSON.stringify([{toJSON() { return undefined; }}]));
t(() => JSON.stringify({a: {get b() { return {c: [1, {d: 2}]}; }}}, null, 2));
t(() => JSON.stringify({a: 1}, (k, v) => { if (k === 'a') throw new Error('rep'); return v; }));
t(() => JSON.stringify({a: [1, 2]}, (k, v) => k === '0' ? undefined : v));
const cyc = {get self() { return cyc; }}; t(() => JSON.stringify(cyc));
const arr = [{toJSON() { return arr; }}]; t(() => JSON.stringify(arr));
t(() => JSON.stringify({get n() { return 12345678901234567890; }, get m() { return -0; }, get s() { return 'q '; }}));
t(() => JSON.stringify({get a() { return 1n; }}));
t(() => JSON.stringify({get a() { return Symbol.iterator; }}));
t(() => JSON.stringify({a: {toJSON(k) { return k; }}, 7: {toJSON(k) { return typeof k; }}}));
t(() => JSON.stringify(Object.defineProperty([1, 2, 3], 1, {get() { return 'G'; }})));
t(() => JSON.stringify({get a() { return new Date(0); }, get u() { return new URL('http://h/'); }}));
t(() => JSON.stringify({get a() { return new Map([[1, 2]]); }, get b() { return new Uint8Array(2); }}));
t(() => JSON.stringify({get a() { return Promise.resolve(); }}));
console.log(out.join('\n'));
