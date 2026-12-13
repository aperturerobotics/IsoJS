// A plain value deeper than 32 levels fails to cross.
let o = 1;
for (let i = 0; i < 33; i++) o = [o];
return o;
