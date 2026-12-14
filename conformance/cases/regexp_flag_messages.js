const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
t(() => new RegExp('a', 'zz'));
t(() => new RegExp('a', 'gg'));
t(() => new RegExp('a', 1));
t(() => new RegExp('a', null));
t(() => RegExp('a', {}));
