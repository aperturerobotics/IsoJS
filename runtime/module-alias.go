package runtime

// ModuleAlias maps an import specifier to a host global name.
type ModuleAlias struct {
	Specifier string
	Global    string
}
