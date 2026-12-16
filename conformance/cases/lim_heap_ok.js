// limits: heap=50000000
const a = [];
for (let i = 0; i < 1000; i++) a.push({ i });
return a.length;
