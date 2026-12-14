const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
t(() => new Array(10000001).length);
t(() => { const a = []; a.length = 10000001; return a.length; });
t(() => new ArrayBuffer(80000001).byteLength);
t(() => Array(5).fill(0).concat(new Array(10000000)).length);
t(() => 'ab'.repeat(2 ** 30).length);
