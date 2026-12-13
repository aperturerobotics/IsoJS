// known-broken: Number toLocaleString ignores the locale's numbering system
const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// Number.prototype.toLocaleString's sign, rounding and digit options, and
// the refused styles and notations.
const f = (o, x) => t(() => x.toLocaleString('en-US', o))
console.log(f({ signDisplay: 'exceptZero' }, 0), f({ signDisplay: 'exceptZero' }, 1), f({ signDisplay: 'always' }, -0), f({ signDisplay: 'negative' }, -0), f({ signDisplay: 'never' }, -5), f({ signDisplay: 'x' }, 1))
console.log(['halfCeil', 'halfFloor', 'halfExpand', 'halfTrunc', 'halfEven', 'ceil', 'floor', 'expand', 'trunc'].map((m) => f({ maximumFractionDigits: 0, roundingMode: m }, -2.5)).join(' '), f({ roundingMode: 'x' }, 1))
console.log(f({ minimumSignificantDigits: 3 }, 1), f({ maximumSignificantDigits: 2, maximumFractionDigits: 3, roundingPriority: 'lessPrecision' }, 1.2345), f({ maximumSignificantDigits: 2, maximumFractionDigits: 3, roundingPriority: 'morePrecision' }, 1.2345))
console.log(f({ minimumFractionDigits: 2, trailingZeroDisplay: 'stripIfInteger' }, 1), f({ minimumFractionDigits: 2, trailingZeroDisplay: 'stripIfInteger' }, 1.5), f({ maximumFractionDigits: 2, roundingIncrement: 5 }, 1.234), f({ useGrouping: 'min2' }, 1234), f({ useGrouping: 'always' }, 1234))
console.log(f({ notation: 'compact' }, 12345), f({ notation: 'scientific' }, 1), f({ notation: 'engineering' }, 1), f({ style: 'unit', unit: 'liter' }, 1), f({ style: 'currency', currency: 'EUR' }, 1), f({ style: 'unit' }, 1))
console.log(t(() => (1234.5).toLocaleString('ar-EG')), t(() => (1234.5).toLocaleString('en-u-nu-thai')), t(() => (1234.5).toLocaleString(['xx', 'fr'])), t(() => 12345678901234567890n.toLocaleString('en-IN')), t(() => (-1n).toLocaleString('en', { signDisplay: 'never' })))
