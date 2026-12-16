// Compiles many patterns under each flag set and prints the source or the error, covering the syntax checker's arms.
const pats = [
  'a{99999999999999999999}', 'a{2,99999999999999999999}', 'a{99999999999}', 'a{3,2}', 'x{1,', '{1}', 'a{,5}', '\\1(a)', '(a)\\2', '\\k<n>(?<n>a)', '\\k<m>', '\\k', '(?<n>a)\\k<n', '(?<n>a)\\k<>',
  '(?', '(?x)', '(?<', '(?<a', '(?<1a>x)', '(?<a-b>x)', '(?<\\u0061>x)\\k<a>', '(?<\\u{62}>x)', '(?<\\ud835\\udc9c>x)', '(?<a\\u200c>x)', '(?<$>x)', '(?<ā>x)',
  '(?i:a)', '(?-i:a)', '(?i-i:a)', '(?ii:a)', '(?-:a)', '(?m-s:a)', '(?z:a)', '(?i', '(?i-', '(?i)',
  '\\0', '\\00', '\\01', '\\08', '\\1', '\\8', '\\9', '\\c', '\\cA', '\\c1', '\\c_', '[\\c_]', '[\\c1]', '[\\c]', '\\x', '\\x4', '\\x41', '\\u', '\\u12', '\\u0041', '\\u{41}', '\\u{110000}', '\\u{}', '\\u{FFFFFFFFFF}', '\\ud83d\\ude00', '\\ud83d\\u{de00}', '\\ud83d', '\\-', '\\/', '\\a', '\\e', '\\_',
  '\\p{L}', '\\p{Lu}', '\\p{Letter}', '\\p{Script=Greek}', '\\p{sc=Grek}', '\\p{Script_Extensions=Latin}', '\\p{scx=Latn}', '\\p{General_Category=Lu}', '\\p{gc=L}', '\\p{Foo}', '\\p{Script=Foo}', '\\p{=x}', '\\p{L', '\\p', '\\P{Any}', '\\p{RGI_Emoji}', '\\P{RGI_Emoji}', '\\p{Basic_Emoji}', '\\p{ASCII_Hex_Digit}', '\\p{Lowercase=Yes}', '\\p{Script=}', '\\p{ Script=Greek}',
  '[a-z]', '[z-a]', '[\\d-z]', '[a-\\d]', '[\\w-\\d]', '[--a]', '[a--]', '[]', '[^]', '[\\b]', '[\\B]', '[\\-]', '[a-]', '[\\p{L}-z]', '[\\q{abc}]',
  '[a--b]', '[a&&b]', '[[a-z]--[aeiou]]', '[[a-z]&&[aeiou]]', '[a&&&b]', '[a&&]', '[&&a]', '[a--b&&c]', '[a&&b--c]', '[ab--c]', '[a-z--b]', '[\\q{abc|d}--\\q{d}]', '[\\q{a|b}]', '[\\q{}]', '[\\q{a\\|b}]', '[\\q{\\}}]', '[\\q{a', '[\\q', '[\\q{a}&&\\q{a}]', '[^\\q{ab}]', '[^\\p{RGI_Emoji}]', '[a(]', '[a)]', '[a{]', '[a}]', '[a/]', '[a|]', '[a!!]', '[a##]', '[a$$]', '[a%%]', '[a**]', '[a++]', '[a,,]', '[a..]', '[a::]', '[a;;]', '[a<<]', '[a==]', '[a>>]', '[a??]', '[a@@]', '[a^^]', '[a``]', '[a~~]', '[\\!]', '[\\&]', '[[a]', '[a]]', '[[]]', '[\\d--\\w]', '[\\p{L}&&\\p{Lu}]', '[[a][b]]', '[a[b]]', '[a-z&&b]', '[\\w\\d--a]',
  '(', ')', 'a)', '(a', '|', 'a||b', '()', '(?:)', '(?=a)*', '(?!a)+', '(?<=a)?', '(?<!a){2}', '\\b*', '^*', '$+', 'a**', 'a+?+', '*', '+a', '?', 'a{1}{2}',
]
const flagSets = ['', 'u', 'v', 'i', 'iu', 'iv']
for (const p of pats) {
  const row = flagSets.map((f) => { try { return new RegExp(p, f).flags || '-' } catch (e) { return e.message } })
  console.log(JSON.stringify(p), row.join(' | '))
}
// Many capture groups and a long pattern.
const many = '(a)'.repeat(300)
console.log(new RegExp(many).exec('a'.repeat(300)).length)
console.log(new RegExp('(?<g' + Array.from({ length: 50 }, (_, i) => i).join('>a)(?<g') + '>a)').exec('a'.repeat(50)).length)
