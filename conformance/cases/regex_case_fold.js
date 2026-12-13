const r = [];
r.push(/ß/i.test('ẞ'), /ß/iu.test('ẞ'));
r.push(/K/i.test('k'), /K/iu.test('k'));
r.push(/[a-z]/i.test('K'), /[^a-z]/i.test('K'));
r.push(/\w/iu.test('ſ'), /\w/i.test('ſ'));
r.push(/(a)\1/i.test('aA'));
r.push(/σ/i.test('ς'), /Σ/iu.test('ς'));
r.push(/\bK/iu.test('K'));
return r
