function g() { for (;;) { try { return 1 } finally { break } } return 3 }
return g()
