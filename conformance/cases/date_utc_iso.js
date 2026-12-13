// known-broken: Date.UTC and getters missing
const d = new Date(Date.UTC(2020, 1, 29, 12, 30, 15, 250))
return [d.toISOString(), d.getTime(), d.getUTCDay()]
