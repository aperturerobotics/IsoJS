try { JSON.stringify(1n); return 'no' } catch (e) { return e.name }
