const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
t(() => 1n >>> 1n);
t(() => { let a = 1n; a >>>= 1n; return a; });
