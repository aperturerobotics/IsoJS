// JSON.parse over arrays of objects whose shapes the parser predicts: non-ASCII
// and escaped keys, mismatches, long numbers, bad escapes and duplicate keys.
const out = [];
const t = (f) => { try { out.push(JSON.stringify(f())); } catch (e) { out.push('E ' + e.constructor.name + ': ' + e.message); } };
t(() => JSON.parse('[{"é":1,"b":2},{"é":3,"b":4},{"é":5,"c":6}]'));
t(() => JSON.parse('[{"a":1,"b":2},{"a":3,"x":4},{"a":5,"b":6,"c":7}]'));
t(() => JSON.parse('[{"a":1,"b":2},{"a":3,1}]'));
t(() => JSON.parse('[{"a":1,"b":2},{"a":3,"b":4 "c":5}]'));
t(() => JSON.parse('[{"a":1,"b":2},{"a":3,"z":4,"y":5}]'));
t(() => JSON.parse('[{"a":1},{"a":2,"b":{"c":1}},{"a":3,"b":{"c":2}},{"a":4,"b":{"d":3}}]'));
t(() => JSON.parse('[{"k\\u00e9":1},{"k\\u00e9":2},{"ké":3}]'));
t(() => JSON.parse('[{"\\ud800":1},{"\\ud800":2}]').length);
t(() => JSON.parse('[1.5, 0.000123456789012345678, 123456789012345678901.25, -1.0e-5, 1E+2, 12345678901234567890]'));
t(() => JSON.parse('"a\\nb\u0001c"'));
t(() => JSON.parse('"a\\nb\\x"'));
t(() => JSON.parse('"abc\\u12"'));
t(() => JSON.parse('"tab\there"'));
t(() => JSON.parse('"x\\"y\\\\z\\/w\\b\\f\\r\\t"'));
t(() => JSON.parse('{"a":1,"a":2}'));
t(() => JSON.parse('[{"a":1,"b":2,"c":3,"d":4,"e":5,"f":6,"g":7,"h":8,"i":9},{"a":1,"b":2,"c":3,"d":4,"e":5,"f":6,"g":7,"h":8,"i":9,"j":10}]').length);
t(() => JSON.parse('[{"a":1,"b":2},{"a":3,"b":4},{"a":5,"b":6,"c":7,"d":8}]'));
t(() => JSON.parse('{"a":{"a":{"a":{}}}}'));
t(() => JSON.parse('[{"a":1},{"a":1,}]'));
t(() => JSON.parse('[{"a":1},{"a":1}x]'));
t(() => JSON.parse('[{"a":1,"b":2},{"a":1,"b":2,]'));
console.log(out.join('\n'));
