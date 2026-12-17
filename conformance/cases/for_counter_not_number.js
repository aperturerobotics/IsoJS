// A counted for loop whose counter or limit stops being a number in the body:
// the fused increment and compare throws (vm.rs 7102).
try { for (let i = 0; i < 3; i++) { console.log('i', String(i)); i = Symbol.iterator; } } catch (e) { console.log(e.constructor.name); }
try { for (let i = 0; i <= 3; i++) { console.log('j', String(i)); i = Symbol.iterator; } } catch (e) { console.log(e.constructor.name); }
try { let lim = 3; for (let i = 0; i < lim; i++) { console.log('k', i); lim = Symbol.iterator; } } catch (e) { console.log(e.constructor.name); }
try { for (let i = 0; i <= 3; i++) { i = 2n; console.log('b', i); i = 5n; } } catch (e) { console.log(e.constructor.name, e.message); }
