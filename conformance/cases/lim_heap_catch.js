// limits: heap=2000000
try {
  const keep = [];
  while (true) keep.push(new Array(1000).fill(1));
} catch (e) {
  console.log("caught");
}
return 1;
