// known-broken: typeof class is object and name is missing
class A {}
return [typeof A, A.name]
