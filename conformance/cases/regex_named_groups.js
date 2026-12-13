// known-broken: match result has no groups
return '2020-12-31'.match(/(?<y>\d{4})-(?<m>\d\d)/).groups
