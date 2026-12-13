// known-broken: JSON.parse accepts a leading zero
try { JSON.parse('01'); return 'accepted' } catch (e) { return e.name }
