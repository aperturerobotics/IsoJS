// limits: heap=4000000
// Growing an array's length past the heap limit through a computed key ends
// the run as running out of memory does.
const k = (n) => n
const a = [1, 2]
a[k('length')] = 1000000
a.length
