// limits: heap=2000000
// The heap limit trips on an object literal's own allocation.
const keep = [];
while (true) keep.push({});
