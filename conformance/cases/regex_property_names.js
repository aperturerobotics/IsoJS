// Property escapes resolved through every lookup path: General_Category long
// and short names, Script long and four letter names, Unknown, Script_Extensions
// that equal and that differ from their Script, derived and listed binary
// properties, and names regress rejects.
const r = [];
const count = (re, s) => (s.match(re) || []).length;
const sample = 'aZ5_ éΑαЖאا٠क०あア一\u{1F600}‍️́͸\u{10FFFF}­ \u{E0001}、ー';
for (const p of [
  'Lu', 'Uppercase_Letter', 'gc=Ll', 'General_Category=Nd', 'LC', 'Cn', 'C', 'Mn', 'P', 'punct', 'digit',
  'sc=Latn', 'Script=Latin', 'sc=Grek', 'sc=Zyyy', 'sc=Zinh', 'sc=Qaai', 'sc=Zzzz', 'sc=Unknown', 'sc=Hira',
  'scx=Hira', 'scx=Latn', 'scx=Zyyy', 'scx=Arab', 'Script_Extensions=Deva', 'scx=Ahom',
  'Alpha', 'Lower', 'Upper', 'Math', 'Cased', 'IDS', 'IDC', 'Gr_Base', 'Gr_Ext', 'DI', 'Assigned', 'Any', 'ASCII',
  'Dash', 'Hex', 'Ideo', 'Pat_Syn', 'QMark', 'STerm', 'Term', 'VS', 'space', 'White_Space', 'NChar', 'RI',
  'XIDS', 'CWCF', 'Emoji', 'ExtPict', 'Bidi_M',
]) {
  r.push(p + ':' + count(new RegExp('\\p{' + p + '}', 'gu'), sample));
}
for (const p of ['Other_Alphabetic', 'Other_Math', 'sc=Unknown2', 'Lowercase_Letters', 'scx=Zzzz2', 'In_Basic_Latin', 'Script=Lu']) {
  try {
    new RegExp('\\p{' + p + '}', 'u');
    r.push(p + ':ok');
  } catch (e) {
    r.push(p + ':' + e.name);
  }
}
r.push(/^\p{ID_Start}\p{ID_Continue}*$/u.test('été_1'));
r.push(/(?<été>x)/u.exec('x').groups['été']);
return r;
