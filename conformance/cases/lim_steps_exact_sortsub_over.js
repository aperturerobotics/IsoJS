// limits: steps=4390
const s=x=>x.map(String).join();const a=[5,1,4,2,3,NaN,-0,0,Infinity,-Infinity,"7",2.5,1e-310,-1e-310];const b=a.slice().sort((p,q)=>q-p);a.sort((p,q)=>p-q);const c=[3,1,2,5,4].toSorted((x,y)=>y-x);let t;try{[2,1,{valueOf(){throw 9}}].sort((p,q)=>p-q)}catch(e){t=e}[s(a),s(b),s(c),t,Object.is(a[a.indexOf(0)],-0)].join("|")
