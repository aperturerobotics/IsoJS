// known-broken: JSON.stringify serializes functions as objects
return JSON.stringify([undefined, function () {}, { f() {} }])
