// A value that shares one object more than 2048 times: the native walk gives
// up and the stepping walk writes the rest, with the same text.
function main() {
  const s = { a: 1, b: [1, 2] }
  const arr = Array(2100).fill(s)
  const text = JSON.stringify(arr)
  const o = {}
  for (let i = 0; i < 2100; i++) o['k' + i] = s
  const t2 = JSON.stringify({ o, tail: [s, 'x'] })
  const t3 = JSON.stringify(arr, null, 1)
  return [text.length, text.slice(0, 40), text.slice(-30), t2.length, t2.slice(-40), t3.length]
}
main()
