// known-broken: compiler overflows the Go stack on return in finally
function f() { try { return 1 } finally { return 2 } }
return f()
