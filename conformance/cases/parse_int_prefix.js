// known-broken: parseInt and parseFloat require the whole string
return [parseInt('12px'), parseFloat('3.5e1x'), parseInt('0x1f'), parseInt('z', 36)]
