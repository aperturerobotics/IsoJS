return JSON.stringify({ b: 1, a: 2 }, (k, v) => typeof v === 'number' ? v + 1 : v)
