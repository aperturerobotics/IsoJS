let x = 'outer'
function f(a = () => x) { let x = 'body'; return a() }
return f()
