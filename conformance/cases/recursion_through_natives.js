// Unbounded recursion through built-ins that call back: each overflows
// the frame depth check before a native depth guard (vm.rs 1971, 2517,
// 2526, 2550, 2664, 2685 stay unreached).
const t = (name, fn) => { try { fn(); console.log(name, 'ok'); } catch (e) { console.log(name, e.constructor.name, e.message); } };
t('map', () => { const f = () => [1].map(f); f(); });
t('call', () => { const f = () => f.call(); f(); });
t('apply', () => { const f = () => Reflect.apply(f, null, []); f(); });
t('bind', () => { let g; const f = () => g(); g = f.bind(null); f(); });
t('getter', () => { const o = { get x() { return this.x; } }; o.x; });
t('tostr', () => { const o = { toString() { return String(o); } }; String(o); });
t('json', () => { const o = { toJSON() { return JSON.stringify(o); } }; JSON.stringify(o); });
t('sort', () => { const f = () => [2, 1].sort(() => f()); f(); });
t('from', () => { const f = () => Array.from({ length: 1 }, f); f(); });
t('callcall', () => { const f = () => Function.prototype.call.call(f); f(); });
t('newfn', () => { class A { constructor() { new A(); } } new A(); });
t('proxyless', () => { const f = () => Object.keys({ get a() { return f(); } }).length + Object.values({ get a() { return f(); } }).length; f(); });
t('replace', () => { const f = () => 'a'.replace('a', f); f(); });
t('reduce', () => { const f = () => [1, 2].reduce(f); f(); });
t('find', () => { const f = () => [1].find(f); f(); });
t('promise', () => { const f = () => new Promise(f); f(); });
