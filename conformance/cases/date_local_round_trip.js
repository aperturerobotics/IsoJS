const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// Local time fields read back what the local constructor and setters wrote,
// in whatever zone the host uses.
const d = new Date(2021, 0, 15, 12, 30, 45, 678)
console.log(d.getFullYear(), d.getMonth(), d.getDate(), d.getDay(), d.getHours(), d.getMinutes(), d.getSeconds(), d.getMilliseconds())
d.setFullYear(2020); d.setMonth(6); d.setDate(31); d.setHours(13); d.setMinutes(5); d.setSeconds(6); d.setMilliseconds(7)
console.log(d.getFullYear(), d.getMonth(), d.getDate(), d.getHours(), d.getMinutes(), d.getSeconds(), d.getMilliseconds())
d.setMonth(1, 20); console.log(d.getMonth(), d.getDate())
d.setFullYear(2019, 11, 30); d.setHours(25, 61, 61, 1001); console.log(d.getFullYear(), d.getMonth(), d.getDate(), d.getHours(), d.getMinutes(), d.getSeconds(), d.getMilliseconds())
const u = new Date(Date.UTC(2021, 6, 1, 12)); u.setUTCMilliseconds(999); console.log(u.toISOString())
console.log(typeof d.getTimezoneOffset(), Number.isInteger(new Date(0).getTimezoneOffset()))
const n = new Date(NaN); console.log(n.getHours(), n.setDate(1), n.getTimezoneOffset(), t(() => n.toDateString()), t(() => n.toTimeString()))
console.log(new Date(2020, 0).getDate(), new Date(99, 0).getFullYear(), new Date(2020, 0, 1, 0, 0, 0, 0).getTime() === new Date('2020-01-01T00:00:00').getTime())
