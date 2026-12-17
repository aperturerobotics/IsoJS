// A thrown error whose extra field holds one object twice.
const o = {a: [1]}; const e = new Error('m'); e.data = [o, o]; throw e;
