// A script's last expression statement is its completion value: the host
// awaits it, so a trailing promise runs its jobs before the result prints.
function f() {
  console.log("hoisted");
}
f();
Promise.resolve(2).then((n) => {
  console.log("job", n);
  return { n, done: true };
});
