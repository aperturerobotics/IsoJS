function main() { const a = []; let x = 1, y = 2, c = true
 for (let i = 0; i < 1; i++) { a[i] = undefined; a[i + 1] = !x; a[i + 2] = x === y; a[i + 3] = x && y; a[i + 4] = c ? x : y; a[i + 5] = typeof x; a[i + 6] = void x; a[i + 7] = x !== y || c } return a }
main()
