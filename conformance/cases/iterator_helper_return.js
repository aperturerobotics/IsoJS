const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
const src = { next: () => ({ value: 1, done: false }), return: () => 1 };
t(() => Iterator.from(src).map((x) => x).return());
t(() => Iterator.from(src).take(1).toArray());
t(() => { for (const x of Iterator.from(src).map((x) => x)) break; return 'done'; });
t(() => Iterator.from(src).drop(0).return());
