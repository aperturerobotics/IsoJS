try { 'x'.repeat(2 ** 30); return 'allocated' } catch (e) { return e.name }
