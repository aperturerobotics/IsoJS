// limits: heap=2000000
// The heap limit trips on an array literal's own allocation.
const keep = [];
while (true) keep.push([]);
