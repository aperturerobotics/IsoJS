const y = /b/y
y.lastIndex = 1
return [y.test('ab'), y.lastIndex, y.test('ab')]
