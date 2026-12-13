// known-broken: replace ignores a callback replacement
return 'a1b2'.replace(/\d/g, (m, i) => `[${m}@${i}]`)
