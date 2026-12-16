const big = "1" + "0".repeat(400000)
console.log(big > 5n, ("-" + big) < 5n, 5n < big, 5n == big)
console.log(("0x" + "f".repeat(300000)) > 1n, ("0b1" + "0".repeat(1048600)) > 1n)
