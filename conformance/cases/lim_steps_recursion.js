// limits: steps=5000
function f(n) { return f(n + 1) + 1; }
try { f(0); } catch (e) { console.log("caught", e.name); }
return "unreachable";
