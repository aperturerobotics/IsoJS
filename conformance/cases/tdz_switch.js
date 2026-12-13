// known-broken: switch case let has no temporal dead zone
try { switch (1) { case 0: let x = 1; case 1: x = 2; return x } } catch (e) { return e.name }
