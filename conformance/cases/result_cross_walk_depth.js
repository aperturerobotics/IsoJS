// A value whose root has a getter takes the walk, which allows 100 levels.
let o = 1;
for (let i = 0; i < 60; i++) o = [o];
return { get g() { return 1 }, o };
