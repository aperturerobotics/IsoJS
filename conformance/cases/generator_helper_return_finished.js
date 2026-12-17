// return() through an iterator helper whose generator has already
// finished: the generator answers without running (vm.rs 4606).
function* g1() { yield 1; }
{ const it = g1(); console.log(JSON.stringify(it.drop(5).next())); console.log(JSON.stringify(it.return(4))); }
{ const it = g1(); it.next(); it.next(); const z = Iterator.prototype.map.call(it, v => v); console.log(JSON.stringify(z.return())); }
{ const it = g1(); it.next(); it.next(); const z = it.filter(Boolean); console.log(JSON.stringify(z.return()), JSON.stringify(z.next())); }
