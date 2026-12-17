// A BigInt.prototype.toJSON and errors with object parts in the completion
// value, which the result walk converts.
BigInt.prototype.toJSON = function (k) { return 'b' + k + ':' + this; };
const e = new Error('m'); e.name = 5; const e2 = new Error(); e2.message = {toString() { return 'T'; }};
[1n, {a: 2n}, e, e2, new Date(0), {toJSON(k) { return 'K' + k; }}]
