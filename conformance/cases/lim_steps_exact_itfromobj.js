// limits: steps=317
let i=0;Iterator.from({next(){return i++<3?{value:i,done:false}:{done:true}}}).toArray();for (const z of [0]);
