// An accessor's getter is not walked; a Map after it still hides the value.
throw { get x() { return () => 1 }, y: [1, [new Map()]] }
