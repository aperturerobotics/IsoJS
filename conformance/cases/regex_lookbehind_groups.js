const r = [];
r.push(/(?<=(\d+)(\d+))$/.exec('1053'));
r.push(/(?<=\1(a))b/.exec('aab'));
r.push(/(?<!a)b/.exec('abcb').index);
r.push('$10 $20'.match(/(?<=\$)\d+/g));
r.push(/(?<=(?<x>a)(?<y>b))c/.exec('abc').groups);
return r
