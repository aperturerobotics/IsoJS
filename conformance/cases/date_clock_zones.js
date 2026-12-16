// clock: now=981173106789 zones=UTC:0,UCT:0,Zulu:0,Z:0,GMT:0,GMT:60,PST:-480,CEST:120,FAR:1500,BAD:NaN,West:-90
// A host clock (psychoscript's ClockProvider) names the local zone and its
// offset. Each day of January 2000 has the zone of the clock line's entry for
// it: the UTC designations Date names "Coordinated Universal Time", GMT at
// offset zero "Greenwich Mean Time", others as given, an offset past 18 hours
// clamped and a non-finite one read as UTC. The clock's time is Date's now.
const t = (f) => { try { return f() } catch (e) { return [e.name, e.message] } }
const out = [Date.now(), new Date().toISOString(), typeof Date(), Date().length > 0]
for (let i = 0; i < 12; i++) {
  const d = new Date(Date.UTC(2000, 0, 1 + i, 12, 34, 56, 789))
  out.push([i, d.toString(), d.toDateString(), d.toTimeString(), d.getHours(), d.getDate(), d.getTimezoneOffset(),
    t(() => d.toLocaleString('en')), t(() => d.toLocaleTimeString('en', { timeZoneName: 'short' })),
    t(() => d.toLocaleString('en', { timeZone: 'UTC' })),
    new Date(2000, 0, 1 + i, 12).toISOString(), Date.parse('2000-01-' + String(1 + i).padStart(2, '0') + 'T12:00'),
    new Date('Jan ' + (1 + i) + ' 2000 12:00').getTime()])
}
const s = new Date(Date.UTC(2000, 0, 6, 12))
s.setHours(1)
out.push(s.toISOString(), new Date(2000, 0, 6).getTimezoneOffset())
return out
