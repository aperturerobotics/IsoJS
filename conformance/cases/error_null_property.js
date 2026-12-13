try { null.x } catch (e) { return [e.name, e instanceof TypeError, e instanceof Error] }
