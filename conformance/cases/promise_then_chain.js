return await Promise.resolve(1).then(x => x + 1).then(x => x * 10)
