return [{ toJSON() { return undefined } }, { toJSON() { return () => 1 } }, { toJSON() { throw new RangeError('tj') } }];
