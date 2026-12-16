const a = JSON.parse('[{"a":1,"b":2},{"a":3,"c":4},{"x":5},{"a":6,"b":7,"c":8},{"b":1,"a":2},{}]')
console.log(a)
for (const s of ['[{"a":1},{"a":1 "b":2}]', '[{"a":1},{"a":1,"b"}]', '[{"a":1},{"a":1,"b":}]', '[{"a":1},{"a":1,}]', '[{"a":1},{"a":1,5:2}]']) { try { JSON.parse(s) } catch (e) { console.log(e.name, e.message) } }
