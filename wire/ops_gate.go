package wire

// GateStatus is the subset the assistant needs before starting a run.
type GateStatus struct {
	On         bool `json:"on"`
	KuraLocked bool `json:"kuraLocked"`
}
