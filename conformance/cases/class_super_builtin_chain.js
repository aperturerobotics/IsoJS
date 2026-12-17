// super reads and writes that reach built-in members on the home object's
// chain: a restricted accessor, a native's own keys, a data property, and a
// class with a static name that is not a string.
const out = [];
const t = (name, f) => { try { out.push(name + ' ' + String(f())); } catch (e) { out.push(name + ' ' + e.constructor.name + ': ' + e.message); } };
t('call-nonstring-name', () => { class C { static name() {} } return C(); });
t('extend-native-renamed', () => { Object.defineProperty(Map, 'name', {value: 5}); class X extends Map {} return X; });
t('key-static-name', () => { const k = 'q'; const o = {[k]: class { static name() {} }}; return typeof o.q.name; });
t('static-super-caller', () => { class A { static m() { return super.caller; } } return A.m(); });
t('static-super-arguments-put', () => { class A { static m() { super.arguments = 1; } } return A.m(); });
t('static-super-name', () => { class A { static m() { return super.name + '|' + super.length; } } return A.m(); });
t('static-super-err', () => { class A extends RangeError { static m() { return super.name + '|' + super.length + '|' + typeof super.captureStackTrace; } } return A.m(); });
t('static-put-length', () => { class A { static m() { super.length = 5; return this.length; } } return A.m(); });
t('static-put-name', () => { class A { static m() { super.name = 'z'; return this.name; } } return A.m(); });
t('static-err-put-length', () => { class A extends Error { static m() { super.length = 7; return this.length; } } return A.m(); });
t('static-err-put-proto', () => { class A extends RangeError { static m() { super.prototype = 1; } } return A.m(); });
t('inst-super-err', () => { class A extends RangeError { m() { return super.name + '|' + super.message + '|' + typeof super.stack; } } return new A('x').m(); });
t('inst-super-err-put', () => { class A extends RangeError { m() { super.name = 'Q'; super.stack = 's'; return this.name + this.stack; } } return new A('x').m(); });
t('inst-super-length', () => { class A { m() { return super.length; } } return new A().m(); });
t('super-put-prim', () => { const o = {m() { super.x = 1; }}; return o.m.call(5); });
t('super-put-own-setter', () => { let s = 0; const o = {m() { super.x = 1; return s; }, set x(v) { s = v + 10; }}; return o.m(); });
t('super-put-own-setter-computed', () => { let s = 0; const k = 'x'; const o = {m() { super[k] = 2; return s; }, set x(v) { s = v + 10; }}; return o.m(); });
t('derived-return-undef', () => { class A {} class B extends A { constructor() { return undefined; } } return new B(); });
t('derived-return-bare', () => { class A {} class B extends A { constructor() { return; } } return new B(); });
t('static-super-caller-put', () => { class A { static m() { super.caller = 1; } } return A.m(); });
t('copied-restricted-setter', () => { const g = Object.getOwnPropertyDescriptor(Function.prototype, 'caller').get; class A {} Object.defineProperty(A.prototype, 'x', {set: g}); class B extends A { m() { super.x = 1; } } return new B().m(); });
t('name-tostring', () => { class C { static name = {toString() { out.push('ran'); return 'T'; }}; } return C(); });
t('name-array', () => { class C { static name = [1, [2, 3]]; } return C(); });
t('name-object', () => { class C { static name = {}; } return C(); });
t('name-number', () => { class C { static name = 7; } return C(); });
t('name-null', () => { class C { static name = null; } return C(); });
t('name-getter', () => { let ran = false; class C { static get name() { ran = true; return 'G'; } } try { C(); } catch (e) { return e.message + ' ' + ran; } });
t('name-throws', () => { class C { static name = {toString() { throw new Error('boom'); }}; } return C(); });
t('name-undefined', () => { class P {} class C extends P { static name = undefined; } return C(); });
t('extend-name-fn', () => { Object.defineProperty(Set, 'name', {value: Map}); class X extends Set {} return X; });
t('extend-name-getter', () => { Object.defineProperty(WeakMap, 'name', {get() { return 'W'; }}); class X extends WeakMap {} return X; });
t('extend-name-deleted', () => { delete Promise.name; class X extends Promise {} return X; });
const href = Object.getOwnPropertyDescriptor(URL.prototype, 'href');
class UA {}
Object.defineProperty(UA.prototype, 'x', {get: href.get, set: href.set});
class UB extends UA { m(v) { super.x = v; return this.href; } r() { return super.x; } }
t('url-set', () => UB.prototype.m.call(new URL('http://a.test/'), 'http://b.test/p'));
t('url-get', () => UB.prototype.r.call(new URL('http://c.test/')));
t('plain-set', () => new UB().m('http://d.test/'));
t('plain-get', () => new UB().r());
t('url-set-bad', () => UB.prototype.m.call(new URL('http://a.test/'), 'nope'));
t('own-copied-get', () => { const u = new URL('http://e.test/'); Object.defineProperty(u, 'y', {get: href.get}); return u.y; });
t('proto-copied-get', () => { const u = new URL('http://f.test/'); const o = {m() { return super.href; }}; return o.m.call(u); });
console.log(out.join('\n'));
