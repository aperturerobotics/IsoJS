// Pattern syntax edges: duplicate names across nested alternatives, \k as
// an identity escape, modifiers, surrogate escapes, property expressions,
// v-mode class set operands and the pattern size limit.
const pats = [
  ['(?:(?<a>x)|(?<a>y))|(?<a>z)', ''], ['(?:(?:(?<a>x)|(?<a>y))|(?<a>z))|(?<a>w)', ''],
  ['((((?<a>x)|(?<b>y))|(?<c>z))|(?<a>w))|(?<a>v)', ''], ['(?:(?:(?:(?<a>1)|(?<a>2))|(?<a>3))|(?<a>4))', ''],
  ['a)', ''], ['(a))', ''], ['\\k(?<a>x)', ''], ['\\k<a>(?<a>x)', ''],
  ['(?i-m-s:x)', ''], ['(?-i-m:x)', ''], ['(?--:x)', ''],
  ['(a)\\2', 'u'], ['(a)\\2', ''], ['\\uD800\\x41', 'u'], ['\\uD800\\u0041', 'u'], ['\\uD800\\uDC00', 'u'],
  ['\\p{a!b}', 'u'], ['\\p{L}\\p{L}', 'u'], ['\\p{a=b=c}', 'u'], ['\\p{L!}', 'u'], ['\\p{Script=Latin}\\p{Script=Latin}', 'u'],
  ['[\\B]', ''], ['[\\k]', ''], ['[\\cA]', ''], ['[\\0]', ''], ['[\\-]', ''], ['[\\c1]', ''], ['[\\b-a]', ''],
  ['[a&&b\\d]', 'v'], ['[\\d&&a\\d]', 'v'], ['[\\d&&ab]', 'v'], ['[\\d&&\\da]', 'v'], ['[\\d&&a[b]]', 'v'],
  ['[a[b]]', 'v'], ['[a-c[b]]', 'v'], ['[\\d&&[a][b]]', 'v'], ['[\\d&&\\d[b]]', 'v'], ['[a-', 'v'], ['[a&', 'v'],
  ['[\0]', 'v'], ['[a\0]', 'v'], ['[\\q{\\x41}]', 'v'], ['[\\q{a-b}]', 'v'], ['[\\q{\\c}]', 'v'], ['[\\q{\\z}]', 'v'],
  ['[a\\q{b}]', 'v'], ['[\\d--a\\q{b}]', 'v'], ['[a--b\\d]', 'v'], ['[\\d--\\d\\p{L}]', 'v'], ['[\\d&&a-b]', 'v'], ['[a-c\\d]', 'v'], ['[\\d&&[a]b]', 'v'], ['[[a]-b]', 'v'], ['[[a]b]', 'v'], ['\\uD800\\x41bc', 'u'], ['\\uD800\\u00410', 'u'],
];
const out = [];
for (const [p, f] of pats) {
  try { new RegExp(p, f); out.push(JSON.stringify(p) + '/' + f + ' ok'); }
  catch (e) { out.push(JSON.stringify(p) + '/' + f + ' ' + e.constructor.name + ': ' + e.message); }
}
try { new RegExp('a'.repeat(1048577)); out.push('big ok'); } catch (e) { out.push('big ' + e.constructor.name + ' ' + e.message.length + ' ' + e.message.slice(-40)); }
try { new RegExp('a'.repeat(1048576)); out.push('edge ok'); } catch (e) { out.push('edge ' + e.message.length); }
console.log(out.join('\n'));
