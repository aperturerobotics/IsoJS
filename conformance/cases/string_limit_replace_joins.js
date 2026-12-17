// limits: strings=3000
// A replace callback's join is a string the live string limit counts: kept
// joins end the run at the limit, as kept + joins do. The callback returns a
// literal, so the join is the only string each step makes.
const keep = [];
for (let i = 0; i < 5000; i++) keep.push('ab'.replace(/a/, () => 'x'));
console.log('unreached', keep.length);
