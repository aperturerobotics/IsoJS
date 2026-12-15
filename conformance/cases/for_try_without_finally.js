// A counting loop whose body has a try with no finally block.
const n = 3;
let caught = 0;
for (let i = 0; i < n; i++) {
  try {
    if (i === 1) throw new Error("x");
  } catch (e) {
    caught++;
  }
}
console.log(caught);
