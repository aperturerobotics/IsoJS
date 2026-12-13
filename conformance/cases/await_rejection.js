try { await Promise.reject(new TypeError('x')) } catch (e) { return e.name }
