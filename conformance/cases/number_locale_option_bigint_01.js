// A BigInt option reads as text for a string option and is refused for a
// number option.
const t = (o) => { try { return (1234.5).toLocaleString("en-US", o) } catch (e) { return e.name + ": " + e.message } }
console.log(t({ style: 3n }))
console.log(t({ minimumFractionDigits: 3n }))
