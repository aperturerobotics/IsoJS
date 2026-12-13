// known-broken: String of a RegExp is [object Object]
return [String(/a\/b/g), /a/.source + /a/gi.flags]
