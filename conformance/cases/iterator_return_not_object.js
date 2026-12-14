const t = (f) => { try { console.log(String(f())); } catch (e) { console.log(e.name + ": " + e.message); } };
const it = { [Symbol.iterator]() { return { next: () => ({ value: 1, done: false }), return: () => 1 }; } };
t(() => { for (const x of it) break; return 'done'; });
t(() => { const [a] = it; return a; });
