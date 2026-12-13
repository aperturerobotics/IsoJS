// known-broken: replace ignores $n and $& patterns
return 'x10-20y'.replace(/(\d+)-(\d+)/, '$2-$1[$&]')
