const log=[];(async()=>{async function* g(){yield Promise.resolve(1); return 2} const it=g(); it.next().then(r=>log.push('n'+r.value)); it.next().then(r=>log.push('r'+r.value))})();Promise.resolve().then(()=>log.push("b")).then(()=>log.push("c")).then(()=>log.push("d")).then(()=>log.push("e")).then(()=>log.push("f")).then(()=>log.push("g"));for(let i=0;i<12;i++)await null;
log
