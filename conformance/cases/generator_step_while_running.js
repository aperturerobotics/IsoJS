// A generator destructuring itself while it runs: stepping a running
// generator throws (vm.rs 7904 for a pattern element, 7946 for a rest).
let it;
function* g() { try { const [a] = it; console.log('a', a); } catch (e) { console.log(e.constructor.name, e.message); } yield 1; }
it = g(); console.log(JSON.stringify(it.next()));
let it2;
function* h() { try { const [...r] = it2; console.log('r', r); } catch (e) { console.log(e.constructor.name, e.message); } yield 2; }
it2 = h(); console.log(JSON.stringify(it2.next()));
let it3;
function* k() { try { for (const v of it3) console.log('v', v); } catch (e) { console.log(e.constructor.name, e.message); } try { console.log([...it3]); } catch (e) { console.log(e.constructor.name, e.message); } yield 3; }
it3 = k(); console.log(JSON.stringify(it3.next()));
