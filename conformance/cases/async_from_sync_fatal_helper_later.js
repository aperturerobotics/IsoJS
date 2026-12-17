const it = [1, 2].values().map((x) => { console.log("map", x); if (x === 2) { const a = []; for (;;) a.push({}); } return x; });
const p = (async () => { try { for await (const x of it) console.log("got", x); } catch (e) { console.log("caught", e.message); } })();
console.log("started");
p;
