// A primitive made iterable through its prototype is collected through its
// iterator, which runs program code, by Uint8Array.from and set.
const out = [];
const t = (name, f) => { try { out.push(name + ' ' + String(f())); } catch (e) { out.push(name + ' ' + e.constructor.name + ': ' + e.message); } };
Number.prototype[Symbol.iterator] = function* () { for (let i = 0; i < this; i++) yield i * 2; };
Boolean.prototype[Symbol.iterator] = function* () { yield this ? 1 : 0; };
t('from-num', () => Uint8Array.from(3).join());
t('from-num-map', () => Int16Array.from(3, (x) => -x).join());
t('from-bool', () => Uint8Array.from(true).join());
t('set-num', () => { const u = new Uint8Array(4); u.set(2, 1); return u.join(); });
t('set-num-far', () => { const u = new Uint8Array(1); u.set(3); return u.join(); });
t('big-from-num', () => BigInt64Array.from(2).join());
t('new-num', () => new Uint8Array(3).join());
console.log(out.join('\n'));
