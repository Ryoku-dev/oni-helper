package settings

// Helper carries the choices used to assemble an answer.
type Helper struct {
	On bool `json:"on"`
	// ModelQuick and ModelAsk are Gate model ids; "" is Auto.
	ModelQuick string   `json:"modelQuick"`
	ModelAsk   string   `json:"modelAsk"`
	Languages  []string `json:"languages"`
	// Rules are the person's own rules for every helper prompt; "" is none.
	Rules string `json:"rules"`
	// Prompts are the built-in prompt templates the person rewrote, by
	// action id.
	Prompts map[string]string `json:"prompts"`
}
