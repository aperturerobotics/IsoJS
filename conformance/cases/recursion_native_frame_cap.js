// Each level of this recursion adds more native frames, three nested
// joins and their conversions, than program frames, so the total frame
// cap ends it before the program depth bound does. The error is left
// uncaught: after it psychoscript keeps failing native calls.
const nest = () => String([[[{toString: nest}]]]);
nest();
