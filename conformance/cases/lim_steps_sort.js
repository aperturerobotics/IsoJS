// limits: steps=50000
const a = [];
for (let i = 0; i < 1000; i++) a.push((i * 7919) % 1000);
console.log("built");
a.sort((x, y) => x - y);
return a[0];
