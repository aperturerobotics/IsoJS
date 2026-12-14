const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
t(() => Buffer.copyBytesFrom(1));
t(() => Buffer.copyBytesFrom('ab'));
t(() => Buffer.from('ab').equals(1));
t(() => Buffer.from('ab').compare('x'));
t(() => Buffer.from('ab').write(1));
t(() => Buffer.from('ab').copy(1));
t(() => Buffer.from('ab').readUInt8('a'));
t(() => Buffer.from('ab').readInt16LE({}));
