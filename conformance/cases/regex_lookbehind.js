// known-broken: Go regexp has no lookbehind
return '$10'.match(/(?<=\$)\d+/)[0]
