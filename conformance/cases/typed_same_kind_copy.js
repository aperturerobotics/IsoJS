// set and from between typed arrays of one kind (or two BigInt kinds) copy
// the bytes straight, from another store.
const out = [];
const t = (name, f) => { try { out.push(name + ' ' + String(f())); } catch (e) { out.push(name + ' ' + e.constructor.name + ': ' + e.message); } };
t('i16-set-i16', () => { const u = new Int16Array(3); u.set(new Int16Array([1, -2]), 1); return u.join(); });
t('i16-from-i16', () => Int16Array.from(new Int16Array([3, 4])).join());
t('big-set-big', () => { const u = new BigInt64Array(2); u.set(new BigUint64Array([5n])); return u.join(); });
t('big-from-big', () => BigUint64Array.from(new BigInt64Array([-1n])).join());
t('u8-set-u8', () => { const u = new Uint8Array(3); u.set(new Uint8Array([9]), 2); return u.join(); });
t('u8-from-u8', () => Uint8Array.from(new Uint8Array([7, 8])).join());
t('new-i16-i16', () => new Int16Array(new Int16Array([5])).join());
console.log(out.join('\n'));
