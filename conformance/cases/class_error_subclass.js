class MyErr extends Error { constructor(m) { super(m); this.name = 'MyErr' } }
try { throw new MyErr('boom') } catch (e) { return [e instanceof MyErr, e instanceof Error, e.message, e.name, String(e)] }
