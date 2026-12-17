// A symbol option reaches the locale host unconverted, which refuses it as
// text or as a number. An object useGrouping is held as its string form, so
// an empty array reads as false and other objects are out of range.
const t = (o) => { try { return (1234.5).toLocaleString("en-US", o) } catch (e) { return e.name + ": " + e.message } }
console.log(t({ style: Symbol.iterator }))
console.log(t({ minimumFractionDigits: Symbol.iterator }))
console.log(t({ useGrouping: Symbol.iterator }))
console.log(t({ roundingIncrement: Symbol.toStringTag }))
console.log(t({ useGrouping: [] }), t({ useGrouping: {} }), t({ useGrouping: () => 1 }))
