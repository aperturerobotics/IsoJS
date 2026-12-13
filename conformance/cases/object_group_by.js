// known-broken: Object.groupBy missing
return Object.groupBy([1, 2, 3], x => x % 2 ? 'odd' : 'even')
