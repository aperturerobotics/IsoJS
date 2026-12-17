// clock: now=1000 zones=UTC:0
// console timers read the run's clock: a fixed clock shows no time passing.
console.time("a");
console.timeLog("a", "x");
console.timeEnd("a");
console.time();
console.time();
console.timeEnd();
console.timeEnd("missing");
