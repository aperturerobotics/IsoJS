// psychoscript bounds the nesting of a source over 512 bytes with a
// byte scan before it parses. This comment makes the source long enough
// for the scan to run, so the lines below reach one of its paths.
// . . . . . . . . . . . . . . . . . . . . . . . . . . . . . .
// . . . . . . . . . . . . . . . . . . . . . . . . . . . . . .
// . . . . . . . . . . . . . . . . . . . . . . . . . . . . . .
// . . . . . . . . . . . . . . . . . . . . . . . . . . . . . .
// . . . . . . . . . . . . . . . . . . . . . . . . . . . . . .
// . . . . . . . . . . . . . . . . . . . . . . . . . . . . . .
let b = 4;
let c = [(b++ / 2)
];
c
