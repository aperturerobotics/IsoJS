// The walk fails past 100 levels.
let o = 1;
for (let i = 0; i < 101; i++) o = [o];
return { get g() { return 1 }, o };
