class A { static x = 1; static { this.y = this.x + 1 } }
return A.y
