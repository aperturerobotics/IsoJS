// Headers met on the internal walk, with and without a replacer list.
const h = new Headers({a: '1', b: '2'});
console.log(JSON.stringify({get h() { return h; }}, ['h', 'a']));
console.log(JSON.stringify({get h() { return h; }}));
console.log(JSON.stringify([{toJSON() { return 1; }}, h], null, 1));
console.log(JSON.stringify({get h() { return new Headers(); }}, ['h']));
console.log(JSON.stringify(h, ['b']));
