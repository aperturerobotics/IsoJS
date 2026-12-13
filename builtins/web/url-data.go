package web

// UrlData stores a parsed URL and its linked URLSearchParams object ID.
type UrlData struct {
	URL    *ParsedURL
	Params ObjID
}
