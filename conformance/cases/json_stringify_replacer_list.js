// known-broken: JSON.stringify ignores a replacer list
return JSON.stringify({ b: 1, a: 2 }, ['a'])
