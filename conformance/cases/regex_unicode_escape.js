// known-broken: regex \u{} escapes unsupported
return /\u{1F600}/u.test('😀')
