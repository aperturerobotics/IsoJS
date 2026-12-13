// known-broken: split ignores a regex separator and the limit
return ['a1b22c'.split(/\d+/), 'a,b,c'.split(',', 2)]
