// known-broken: JSON.stringify ignores toJSON
return JSON.stringify({ toJSON() { return { x: 1 } } })
