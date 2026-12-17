// A DataView as the program's result cannot cross to the host.
console.log(1);
new DataView(new ArrayBuffer(2));
