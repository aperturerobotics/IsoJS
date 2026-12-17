const it = { [Symbol.iterator]() { return { next() { const a = []; for (;;) a.push({}); } }; } };
(async () => { try { for await (const x of it); } catch (e) { console.log("caught", e.message); } })();
console.log("started");
