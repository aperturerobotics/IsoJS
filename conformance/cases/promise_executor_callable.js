const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
t(() => new Promise(Math.max));
t(() => new Promise(console.log));
t(() => new Promise(Math.max.bind(null)));
t(() => new Promise(class {}));
t(() => new Promise(1));
t(() => Promise());
