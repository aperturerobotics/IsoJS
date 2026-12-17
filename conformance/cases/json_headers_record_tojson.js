// A Headers value is written as the record of its entries on a fresh
// native walk; when that record would run program code through
// Object.prototype.toJSON the Headers writes nothing.
const out = [];
const t = (f) => { try { out.push(String(f())); } catch (e) { out.push('E ' + e.constructor.name + ': ' + e.message); } };
const o = Object.create(null);
o.h = new Headers({a: '1'});
o.n = 2;
const def = (d) => Object.defineProperty(Object.prototype, 'toJSON', Object.assign({configurable: true}, d));
def({get() { return undefined; }});
t(() => JSON.stringify(o, (k, v) => v));
t(() => JSON.stringify([new Headers({b: '2'})], (k, v) => v));
t(() => JSON.stringify(o));
t(() => JSON.stringify(o, ['h', 'a']));
t(() => JSON.stringify(new Headers({c: '3'})));
delete Object.prototype.toJSON;
def({get() { return this instanceof Headers ? undefined : function () { return 'T'; }; }});
t(() => JSON.stringify([o], (k, v) => v));
t(() => JSON.stringify(Object.assign(Object.create(null), {h: new Headers({c: '3'})}), (k, v) => v));
delete Object.prototype.toJSON;
def({set(x) {}});
t(() => JSON.stringify(o));
delete Object.prototype.toJSON;
def({value: 7, writable: true});
t(() => JSON.stringify(o));
delete Object.prototype.toJSON;
Headers.prototype.toJSON = null;
def({value: function () { return 'P'; }, writable: true});
t(() => JSON.stringify(o));
t(() => JSON.stringify([new Headers({d: '4'})], null, 1));
t(() => JSON.stringify(o, (k, v) => v));
delete Object.prototype.toJSON;
t(() => JSON.stringify(o));
delete Headers.prototype.toJSON;
t(() => JSON.stringify(o, null, 2));
console.log(out.join('\n'));
