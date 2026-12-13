const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// toDateString, toTimeString and toString forms for a UTC instant.
const d = new Date(Date.UTC(2021, 0, 15, 12, 30, 45))
console.log(d.toDateString().length > 0, typeof d.toTimeString(), String(new Date(NaN)))
console.log(d.toISOString(), d.toUTCString(), d.toJSON())
