// known-broken: Math.max and min ignore the sign of zero
return [Object.is(Math.max(-0, 0), 0), Object.is(Math.min(0, -0), -0)]
