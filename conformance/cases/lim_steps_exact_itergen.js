// limits: steps=155
function*g(){yield 1;yield 2;yield 3};let s=0;for(const k of g()){if(k>2)break;s+=k};s+[...g()].length
