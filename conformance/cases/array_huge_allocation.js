// known-broken: native Array allocation ignores heap and time limits
try { new Array(2 ** 31).fill(0); return 'allocated' } catch (e) { return e.name }
