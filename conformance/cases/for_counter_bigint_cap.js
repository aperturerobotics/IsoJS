// A counted for loop whose BigInt counter passes the BigInt size cap at the
// fused increment (vm.rs 5267 when the counter starts as a BigInt).
const half = 2n ** (2n ** 20n - 65n);
const top = half - 1n + half;
try { for (let i = 0; i < 3; i++) { i = top; } } catch (e) { console.log(e.constructor.name, e.message); }
try { for (let i = 0; i <= 3; i++) { i = top; } } catch (e) { console.log(e.constructor.name, e.message); }
try { for (let i = 0; i < 3; i++) { i = Symbol.iterator; } } catch (e) { console.log(e.constructor.name); }
try { for (let i = top; i < 3; i++) { console.log('never'); } } catch (e) { console.log('init', e.constructor.name); }
try { for (let i = top - 1n; i <= top; i++) { console.log('body'); } } catch (e) { console.log('init le', e.constructor.name, e.message); }
