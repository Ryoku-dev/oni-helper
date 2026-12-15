package wire

// The optional handoff interface uses only these fields. Standalone mode
// has no chat host and never submits a question to an agent.
const ChatKindAsk = "ask"

type ChatInfo struct {
	ID string `json:"id"`
}

type ChatNewArgs struct {
	Harness string `json:"harness,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Title   string `json:"title,omitempty"`
	Origin  string `json:"origin,omitempty"`
}

type ChatPromptArgs struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type ChatPromptResult struct {
	Turn int `json:"turn"`
}
