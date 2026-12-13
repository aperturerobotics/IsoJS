const h = "😀".at(0), l = "😀".at(1)
return [h.length, (h + l) === "😀", (h + l).length, h.charCodeAt(0), JSON.stringify(h), String.fromCharCode(0xD83D).length, "\uD83D".length, ("\uD83D" + "\uDE00") === "😀", [..."a\uD83Db"].length, `${h}${l}` === "😀", [h, l].join("") === "😀", JSON.stringify(["a\uDE00b", "\u{10FFFF}".length, "x".repeat(40) + h + l === "x".repeat(40) + "😀"])]
