try { new Array(2 ** 31).fill(0); return 'allocated' } catch (e) { return e.name }
