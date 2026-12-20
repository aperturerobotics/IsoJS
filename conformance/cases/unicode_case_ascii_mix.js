// Case mapping and normalization of text mixing ASCII with characters that
// have special sequences, decompositions or final sigma rules: ASCII bytes
// map directly and the rest through the Unicode tables.
const words = ['Straße', 'ÉCOLE', 'naïve', 'ΟΔΟΣ ΟΔΟΣ', 'İstanbul', 'ǄEMAL ǅ', 'größer', 'café',
  'ﬁx ﬀ', 'Kelvin K', 'áb̧c', 'x\ud800y', 'AZaz@[`{', ' ½ ㎒', '한국어 abc', 'ŉ ΐ']
const out = []
for (const w of words) {
  out.push([w.toUpperCase(), w.toLowerCase(), w.normalize('NFD'), w.normalize('NFC'),
    w.normalize('NFKD'), w.normalize('NFKC'), w.toUpperCase().length, w.normalize('NFD').length])
}
return out
