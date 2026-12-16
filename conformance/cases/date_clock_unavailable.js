// clock: now=error zones=PST:-480
// A host clock that can't tell the time: Date.now, Date() and new Date()
// throw its error, while dates from a time value, text or components still
// read the clock's zone.
const t = (f) => { try { return f() } catch (e) { return [e.name, e.message, e instanceof Error] } }
return [t(() => Date.now()), t(() => Date()), t(() => new Date()), t(() => new Date(0).toString()),
  t(() => new Date(2020, 5, 1).toISOString()), t(() => Date.parse('2020-06-01T00:00')), t(() => new Date(0).getTimezoneOffset())]
