// known-broken: arguments aliases parameters in strict code
'use strict'
function f(a) { a = 2; return arguments[0] }
return f(1)
