// Sloppy code keeps legacy octal numbers and string escapes, a repeated
// parameter name binds its last argument, a template tag sees an invalid
// escape as undefined, and let followed by a name on the next line declares.
const t = (f) => { try { return f(); } catch (e) { return e.name + ': ' + e.message; } };
console.log(010, 0777, 08, 09.5, 019e1, 00);
console.log(['\101', '\0', '\08', '\8', '\9', '\400', '\1234'].map((s) => s.length + ':' + [...s].map((c) => c.charCodeAt(0)).join('/')).join(' '));
function dup(a, a) { return a; }
console.log(dup(1, 2), dup(1));
const tag = (s) => s.map((x) => x === undefined ? 'U' : x).join('|') + ' ' + s.raw.join('|');
console.log(tag`a\1b${0}c\xZ`, tag`\u{`, tag`\08`);
console.log(t(() => { var x = 1; return delete x; }));
let
lx = 3;
console.log(lx);
console.log(t(() => 2 ** -1), t(() => (-2) ** 2), (null ?? 1) || 2);
