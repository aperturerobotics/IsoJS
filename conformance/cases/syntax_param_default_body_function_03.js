function f(a = g) { { function g() { return 1 } } return a } try { console.log(typeof f()) } catch (e) { console.log(e.name) }

