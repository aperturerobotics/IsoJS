// limits: strings=60000
const keep = []; const base = "abcdefghijklmnopqrstuvwxyz".repeat(4);
for (let i = 0; ; i++) keep.push(base.slice(i % 50, 60 + (i % 37)));
