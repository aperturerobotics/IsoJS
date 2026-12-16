const o = { charCodeAt: String.prototype.charCodeAt }
console.log(String.prototype.charCodeAt.call(123, 1), String.prototype.charCodeAt.call(true), String.prototype.charCodeAt.call(45, "1"))
