// A rejection with a boolean nobody handles ends the run.
async function f() { await null; throw false }
f()
