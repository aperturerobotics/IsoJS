const C = class Inner { static who() { return Inner.name } }
return [C.who(), typeof Inner]
