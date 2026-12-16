// host: fixture
// A function that crossed in a call's result passes back as itself to a
// function that takes functions; any other function is refused.
const { f, g } = host.value('functions');
const back = host.value('functions')[''];
console.log(host.takes(f), host.takes(g), host.takes({ a: f, b: [g, 1] }), host.takes(f, g));
console.log(typeof back);
for (const bad of [host.echo, back, () => 1, function named() {}, class C {}, Math.max, f.bind(null), host.value('functions')]) {
  try {
    console.log(host.takes(bad));
  } catch (e) {
    console.log(e.constructor.name, e.message);
  }
}
for (const call of [() => host.show(f), () => host.echo({ f }), () => host.takes({ get x() { return f; } })]) {
  try {
    console.log(call());
  } catch (e) {
    console.log(e.constructor.name, e.message);
  }
}
const later = host.value('functions').f;
console.log(host.takes(later), later === f);
