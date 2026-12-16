// The live object limit trips on an object literal's own allocation.
const keep = [];
while (true) keep.push({});
