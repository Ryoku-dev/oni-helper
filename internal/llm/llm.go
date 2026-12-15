// Package llm holds the messages in an in-memory helper thread.
package llm

type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

type Image struct {
	Mime string
	Data []byte
}

type Message struct {
	Role    Role
	Content string
	Images  []Image
}
