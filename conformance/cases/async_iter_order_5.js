const log=[];(async()=>{for await (const x of [Promise.resolve(1),2]) log.push('a'+x)})();Promise.resolve().then(()=>log.push("b")).then(()=>log.push("c")).then(()=>log.push("d")).then(()=>log.push("e")).then(()=>log.push("f")).then(()=>log.push("g"));for(let i=0;i<12;i++)await null;
log
