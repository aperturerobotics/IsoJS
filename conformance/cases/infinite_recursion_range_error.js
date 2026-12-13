function g() { return g() + 1 }
try { g() } catch (e) { return e.name }
