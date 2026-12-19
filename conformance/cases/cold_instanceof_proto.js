// instanceof reads a class's own prototype and walks the left operand's chain.
class A {}
class B extends A {}
class C {}
const b = new B();
console.log(b instanceof B, b instanceof A, b instanceof C, 1 instanceof A, null instanceof A);

// An object made from a prototype answers by its chain.
const made = Object.create(B.prototype);
const bare = Object.create(null);
console.log(made instanceof A, made instanceof B, bare instanceof A);

// An arrow function has no prototype, and a non-callable right side throws.
const arrow = () => 1;
for (const rhs of [arrow, {}, 3]) {
  try {
    console.log(b instanceof rhs);
  } catch (e) {
    console.log(e instanceof TypeError);
  }
}
