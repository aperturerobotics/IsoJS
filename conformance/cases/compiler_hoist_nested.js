function f() { g(); { h() } function g() { console.log("g") } { function h() { console.log("h") } } }
f()
