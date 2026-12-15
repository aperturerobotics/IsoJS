const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// Time zone names in every timeZoneName style and in the full and long time
// styles: fixed-offset zones and their aliases, metazone zones in standard
// and daylight time, zones with half and quarter hour offsets, offset zones,
// and locales whose patterns, separators and digits differ.
const zones = ['UTC', 'UCT', 'Zulu', 'Etc/UTC', 'Etc/Universal', 'GMT', 'Etc/GMT', 'Etc/GMT0', 'Greenwich',
  'Etc/GMT+5', 'Etc/GMT-14', 'Europe/London', 'Europe/Dublin', 'America/New_York', 'America/Los_Angeles',
  'America/Phoenix', 'America/Indiana/Knox', 'Asia/Tokyo', 'Asia/Kolkata', 'Asia/Kathmandu', 'Australia/Sydney',
  'Australia/Eucla', 'Pacific/Chatham', 'Africa/Casablanca', 'America/Sao_Paulo', '+05:30', '-08:00']
const times = [0, Date.UTC(2020, 0, 15, 12), Date.UTC(2020, 6, 15, 12), Date.UTC(1890, 0, 1)]
const styles = ['short', 'long', 'shortOffset', 'longOffset', 'shortGeneric', 'longGeneric']
const out = []
for (const z of zones) {
  for (const s of styles) {
    out.push([z, s, times.map((ms) => t(() => new Date(ms).toLocaleTimeString('en', { timeZone: z, timeZoneName: s, hour: 'numeric' })))])
  }
}
const d = new Date(Date.UTC(2021, 6, 4, 15, 6, 7))
for (const tag of ['de', 'fr', 'ja', 'ar-EG', 'mr', 'hi', 'zh-Hant', 'es-MX', 'en-GB', 'ru']) {
  for (const z of ['America/New_York', 'Europe/Berlin', 'Asia/Kolkata', 'UTC', '+03:00']) {
    out.push([tag, z,
      t(() => d.toLocaleString(tag, { timeZone: z, dateStyle: 'medium', timeStyle: 'full' })),
      t(() => d.toLocaleTimeString(tag, { timeZone: z, timeStyle: 'long' })),
      ...styles.map((s) => t(() => d.toLocaleDateString(tag, { timeZone: z, timeZoneName: s })))])
  }
}
out.push(t(() => d.toLocaleString('en', { timeZone: 'UTC', timeZoneName: 'short', year: 'numeric', month: 'long' })))
out.push(t(() => d.toLocaleString('en', { timeZone: 'UTC', timeZoneName: 'long', weekday: 'long' })))
out.push(t(() => new Intl.DateTimeFormat('en', { timeZone: 'Asia/Tokyo', timeZoneName: 'longGeneric' }).format(d)))
return out
