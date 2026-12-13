// known-broken: replace ignores $<name> patterns
return '2020-12'.replace(/(?<y>\d+)-(?<m>\d+)/, '$<m>/$<y>')
