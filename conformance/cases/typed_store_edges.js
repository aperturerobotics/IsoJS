// Typed array edges: a write to a getter-only view property, set from a view
// of the same store (with and without an offset), set from an iterable that
// is not stepped natively, a length from undefined, and Node's lenient base64.
const out = [];
const t = (name, f) => { try { out.push(name + ' ' + String(f())); } catch (e) { out.push(name + ' ' + e.constructor.name + ': ' + e.message); } };
t('buffer-write', () => { const u = new Uint8Array(2); u.buffer = 1; return u.buffer.byteLength; });
t('byteoffset-write', () => { const u = new Uint8Array(2); u.byteOffset = 1; return u.byteOffset; });
t('set-same', () => { const u = new Uint8Array([1, 2, 3, 4]); u.set(u.subarray(0, 2)); return u.join(); });
t('set-same-off', () => { const u = new Uint8Array([1, 2, 3, 4]); u.set(u.subarray(0, 2), 2); return u.join(); });
t('set-same-i16', () => { const u = new Int16Array([1, 2, 3, 4]); u.set(u.subarray(1, 3), 0); return u.join(); });
t('set-same-far', () => { const u = new Uint8Array([1, 2, 3]); u.set(u.subarray(0, 2), 2); return u.join(); });
t('set-same-neg', () => { const u = new Uint8Array([1, 2, 3]); u.set(u.subarray(0, 1), -1); return u.join(); });
t('set-same-big', () => { const u = new BigInt64Array([1n, 2n]); u.set(u.subarray(1), 0); return u.join(); });
t('set-same-empty', () => { const u = new Uint8Array([1, 2]); u.set(u.subarray(0, 0), 1); return u.join(); });
function* g() { yield 7; yield 300; }
t('set-gen', () => { const u = new Uint8Array(4); u.set(g(), 1); return u.join(); });
t('set-gen-big', () => { const u = new BigInt64Array(3); u.set((function* () { yield 2n; })()); return u.join(); });
t('set-iterobj', () => { const u = new Int16Array(3); u.set({[Symbol.iterator]() { let i = 0; return {next: () => ({done: i > 1, value: -(++i)})}; }}); return u.join(); });
t('set-gen-far', () => { const u = new Uint8Array(1); u.set(g()); return u.join(); });
t('set-gen-throw', () => { const u = new Uint8Array(3); u.set((function* () { yield 1; throw new Error('g'); })()); return u.join(); });
t('from-gen-map', () => Uint8Array.from(g(), (x, i) => x + i).join());
t('from-like-map', () => Uint8Array.from({length: 2, 0: 5, 1: 6}, (x) => x * 2).join());
t('new-undef', () => new Uint8Array(undefined).length);
t('new-frac', () => new Int16Array(2.9).length);
t('node-b64-ws', () => Buffer.from(' AQ ID\n', 'base64').join());
t('node-b64-stop', () => Buffer.from('AQ!ID', 'base64').join());
t('node-b64-url', () => Buffer.from('-_8 =AA', 'base64url').join());
console.log(out.join('\n'));
const nb = (s) => { try { return Buffer.from(s, "base64").join(); } catch (e) { return e.constructor.name; } };
console.log([nb('AQ ID'), nb('AQ\u3000ID'), nb('AQ\ufeffID'), nb('AQ\u00e9ID'), nb('AQ\ud800ID'), nb('A'), nb('AQ'), nb('AQI'), nb('A=QID'), nb('\tAQ\vI\fD\r'), nb('AQ ID '), nb('AQ\u0085ID'), nb('AQ\u2028ID')].join(' | '));
