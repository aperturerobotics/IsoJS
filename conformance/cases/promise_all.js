return await Promise.all([1, Promise.resolve(2), (async () => 3)()])
