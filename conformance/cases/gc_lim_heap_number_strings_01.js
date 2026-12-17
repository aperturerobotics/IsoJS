// limits: heap=3000000
// gc: on
// The measure counts sixteen bytes per kept string and per element, so
// kept number strings pass the heap limit.
const keep = []
for (let i = 0; i < 100000; i++) keep.push(String(i))
console.log(keep.length)
