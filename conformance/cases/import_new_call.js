const r = [];
try { new import('a'); } catch (e) { r.push(e); }
return r;
