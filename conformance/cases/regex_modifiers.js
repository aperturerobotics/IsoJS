const r = [];
r.push(/(?i:a)b/.test('Ab'), /(?i:a)b/.test('AB'));
r.push(/(?-i:a)b/i.test('aB'), /(?-i:a)b/i.test('AB'));
r.push(/(?s:.)./.test('\nx'), /(?s:.)./.test('x\n'));
r.push(/(?m:^b)/.test('a\nb'), /^b/.test('a\nb'));
r.push(/(?i-s:a.)/s.test('A\n'));
return r
