package run

// InboxItem is a completed host call waiting to settle its promise.
type InboxItem struct {
	Promise    ID
	Settlement Settlement
}
