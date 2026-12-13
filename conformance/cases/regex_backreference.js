// known-broken: Go regexp has no backreferences
return /(\w)\1/.exec('hello')[0]
