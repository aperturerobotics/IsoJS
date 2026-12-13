const r = [];
r.push(/\p{Lu}+/u.exec('abcÄÖÜdef')[0]);
r.push(/\p{Script=Greek}+/u.exec('xαβγy')[0]);
r.push(/\P{L}+/u.exec('ab12cd')[0]);
r.push(/\p{Emoji_Presentation}/u.test('😀'));
r.push(/[\p{N}_]+/u.exec('a_12_b')[0]);
r.push(/\p{RGI_Emoji}/v.exec('a👍🏽b')[0].length);
r.push(String(/\p{L}/));
return r
