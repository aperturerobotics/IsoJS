function f(a = () => g()) { function g() { return 7 } return a() } try { console.log(f()) } catch (e) { console.log(e.name) }

