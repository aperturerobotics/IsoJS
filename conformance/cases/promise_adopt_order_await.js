const log=[];(async()=>{await Promise.resolve(1);log.push('a')})();Promise.resolve().then(()=>log.push("b")).then(()=>log.push("c")).then(()=>log.push("d")).then(()=>log.push("e")).then(()=>log.push("f"));for(let i=0;i<8;i++)await null;
log
