let f
try { throw [4] } catch ([e]) { f = () => e }
f()
