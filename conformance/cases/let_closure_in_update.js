// known-broken: let loop bindings are not copied per iteration
const fs = []
for (let i = 0; i < 3; fs.push(() => i), i++) {}
return fs.map(f => f())
