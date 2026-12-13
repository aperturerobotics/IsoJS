return JSON.parse('[1,{"a":2}]', (k, v) => typeof v === 'number' ? v * 10 : v)
