const r = [];
r.push(/(?:(a)|b)+/.exec('ab'));
r.push(/(z)((a+)?(b+)?(c))*/.exec('zaacbbbcac'));
r.push(/(a*)+/.exec('b'));
r.push(/(?:(?<x>a)|(?<x>b))+/.exec('ab').groups.x);
r.push('aaa'.replace(/(a)|b/g, '[$1]'));
return r
