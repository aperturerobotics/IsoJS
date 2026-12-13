// known-broken: AggregateError global missing
const ae = new AggregateError([1], 'agg')
return [ae.errors, ae.message]
