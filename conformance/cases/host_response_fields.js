// host: fixture
// A streaming response crosses as a plain object: its fields, a live bodyUsed,
// the reading methods, and a body with a live locked and the stream methods.
const r = host.respond('text')
const d = Object.getOwnPropertyDescriptor(r, 'bodyUsed')
const ld = Object.getOwnPropertyDescriptor(r.body, 'locked')
const empty = host.respond('empty')
const moved = host.respond('redirected')
return [
  [r.type, r.url, r.status, r.statusText, r.ok, r.redirected, [...r.headers]],
  Object.keys(r),
  Object.getOwnPropertyNames(r),
  Object.getOwnPropertyNames(r.body),
  [typeof d.get, d.enumerable, d.configurable, d.get.name, 'set' in d, d.set],
  [typeof ld.get, ld.enumerable, ld.configurable, ld.get.name],
  [r.bodyUsed, r.body.locked, r.text.name, r.text.length, r.body.cancel.length, r.clone.name],
  [r.body[Symbol.asyncIterator].name, r.body.getReader.name, r.body.getReader.length],
  [empty.status, empty.statusText, empty.ok, empty.body, empty.bodyUsed],
  [moved.type, moved.status, moved.ok, moved.redirected, moved.url],
  r.headers.get('X-A'),
  JSON.stringify(r),
]
