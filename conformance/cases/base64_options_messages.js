const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
t(() => new Uint8Array(1).toBase64(1));
t(() => new Uint8Array(1).toBase64(null));
t(() => Uint8Array.fromBase64('', 'x'));
t(() => new Uint8Array(1).setFromBase64('', 2));
t(() => new Uint8Array(1).toBase64(Math));
t(() => new Uint8Array(1).toBase64({ alphabet: 'bad' }));
t(() => new Uint8Array(1).toHex(1));
