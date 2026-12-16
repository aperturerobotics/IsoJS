// limits: heap=2000000
// The heap limit trips on a closure's own allocation.
const keep = [];
while (true) keep.push(() => 0);
