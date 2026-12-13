// known-broken: compiler overflows the Go stack on break in finally
function g() { for (;;) { try { return 1 } finally { break } } return 3 }
return g()
