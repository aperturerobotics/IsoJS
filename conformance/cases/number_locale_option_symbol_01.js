// A Symbol option ends the run with a TypeError no catch sees.
const t = (o) => { try { return (1234.5).toLocaleString("en-US", o) } catch (e) { return e.name + ": " + e.message } }
console.log(t({ style: Symbol("s") }))
