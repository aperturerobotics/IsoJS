// known-broken: Date has no toJSON
return JSON.stringify({ d: NaN, e: -0, i: Infinity, f: new Date(0) })
