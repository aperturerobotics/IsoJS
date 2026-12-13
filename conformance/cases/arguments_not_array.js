// known-broken: arguments object is a real Array
function f() { return Array.isArray(arguments) }
return f()
