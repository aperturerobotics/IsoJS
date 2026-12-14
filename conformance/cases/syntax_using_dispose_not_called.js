const log = [];
{ using x = { [Symbol.dispose]() { log.push('d1'); } }; using y = { [Symbol.dispose]() { log.push('d2'); } }; log.push('body'); }
return log;
