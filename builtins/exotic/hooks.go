package exotic

// Hooks groups the subsystem delegates invoked by exotic object operations.
type Hooks struct {
	RegExp RegExpHooks
	Bytes  BytesHooks
	Web    WebHooks
	Date   DateHooks
}
