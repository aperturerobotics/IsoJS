// known-broken: String.prototype.normalize missing
return 'e\u0301'.normalize('NFC').length
