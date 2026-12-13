// known-broken: integer keys are not ordered first
return Object.keys({ b: 1, 2: 1, a: 1, 1: 1, '-1': 1 })
