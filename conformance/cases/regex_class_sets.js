const r = [];
r.push('a1b2c3'.match(/[\w--\d]/gv).join(''));
r.push('abcxyz'.match(/[[a-z]&&[a-c]]/gv).join(''));
r.push(/^[\q{abc|d}]+$/v.test('abcdabc'));
r.push(/[\q{abc|d}]/v.exec('xabc')[0]);
r.push(/[^\d\s]+/v.exec('12 ab 3')[0]);
r.push(/[[a-z]--[aeiou]]+/v.exec('aebcdi')[0]);
return r
