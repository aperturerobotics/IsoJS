const log = [];
for (using x of [{ [Symbol.dispose]() { log.push('it'); } }]) { log.push('body'); }
return [log, typeof DisposableStack, typeof SuppressedError];
