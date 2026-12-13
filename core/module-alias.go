package core

// ModuleAlias maps a module specifier (such as "std:fs") to a global name (such as "fs").
type ModuleAlias struct {
	Specifier string
	Global    string
}
