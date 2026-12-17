const it = [1, 2].values().map((x) => { console.log("map", x); const a = []; for (;;) a.push({}); });
const p = (async () => { try { for await (const x of it); } catch (e) { console.log("caught", e.message); } })();
console.log("started");
p;
