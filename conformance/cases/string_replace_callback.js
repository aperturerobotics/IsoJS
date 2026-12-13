return 'a1b2'.replace(/\d/g, (m, i) => `[${m}@${i}]`)
