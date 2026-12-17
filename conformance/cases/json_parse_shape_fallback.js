// JSON.parse objects that leave the predicted shape: malformed members after
// the mismatch, and objects too large for the prediction table.
const t = (s) => { try { console.log(JSON.stringify(JSON.parse(s))); } catch (e) { console.log(e.message); } };
t('[{"a":1,"b":2},{"x":1, 2}]');
t('[{"a":1,"b":2},{"x":1 "y":2}]');
t('[{"a":1,"b":2},{"a":1,"y":2},{"a":1,"y":3}]');
t('[{"a":1,"b":2},{"x":1,"y":2},{"x":3,"y":4}]');
t('[{"a":1,"b":2},{"a":1,"b":2,"c":3},{"a":1,"b":2,"c":3}]');
t('[{"a":1},{"a":1,"b":2,"c":3,"d":4,"e":5,"f":6,"g":7,"h":8,"i":9}]');
t('[{"a":1,"b":2},{"a":1,"b":2,"c":3 x}]');
t('[{"a":1,"b":2},{"a":1,"b":2,"c" 3}]');
t('[{"a":1,"b":2},{"a":1,"b":2,"c":3,]');
t('[{"a":1,"b":2,"c":3},{"a":1,"b":2,"x":3},{"a":1,"b":2,"x":4}]');
const many = (p) => '{' + Array.from({length: 20}, (_, i) => '"' + p + i + '":' + i).join(',') + '}';
t('[{"a":1},' + many('k') + ']');
t('[{"a":1,"b":2},{"x":1}]');
