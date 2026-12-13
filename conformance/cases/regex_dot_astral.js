// known-broken: dot matches an astral character without the u flag
return [/^.$/.test('😀'), /^.$/u.test('😀')]
