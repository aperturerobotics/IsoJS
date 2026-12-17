const it = { [Symbol.iterator]() { return { next() { console.log("next"); const a = []; for (;;) a.push({}); } }; } };
async function* g() { console.log("g"); yield* it; }
const p = g().next();
console.log("started");
p.then(() => console.log("then"), (e) => console.log("rejected", e.message));
