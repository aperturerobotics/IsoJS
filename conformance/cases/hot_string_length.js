// A loop bounded by a string's length reads it in the hot loop once the
// string is measured; a rope or a string no read has measured yet takes the
// full read, which measures it.
function count(s, c) {
  let n = 0;
  for (let i = 0; i < s.length; i++) {
    if (s[i] === c) n++;
  }
  return n;
}
console.log(count('', 'a'), count('banana', 'a'), count('é\u{1F600}a', 'a'), count('\u{1F600}'.repeat(3), 'x'));

let rope = 'xa';
for (let i = 0; i < 8; i++) rope = rope + 'ba';
console.log(count(rope, 'a'), rope.length);

function grow(s) {
  let n = 0;
  for (let i = 0; i < s.length; i++) {
    if (i < 5) s = s + 'é';
    n++;
  }
  return n + ':' + s.length;
}
console.log(grow('ab'), grow(''));

function lengths(a) {
  let t = 0;
  for (let i = 0; i < a.length; i++) {
    const s = a[i];
    t += s.length;
  }
  return t;
}
console.log(lengths(['ab', '', 'é', '\u{1F600}', 'x'.repeat(40)]));
console.log(lengths(['ab', [1, 2, 3], { length: 7 }, 'z']));
console.log(lengths([1, true, 'ab']));
