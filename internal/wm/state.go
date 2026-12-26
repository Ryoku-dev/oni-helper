// Package wm reads the installed desktop's provider-neutral state.
package wm

import (
	"context"
	"encoding/json"
	"os/exec"
)

type Window struct {
	ID, AppID, Title, Workspace, Output string
	Pid, FocusOrder                     int
	X, Y, Width, Height                 int
	Placed                              bool
}
type Output struct {
	Name, ActiveWorkspace string
	Width, Height, X, Y   int
	Scale                 float64
}
type Snapshot struct {
	FocusedOutput string
	Windows       []Window
	Outputs       []Output
}

func State(ctx context.Context) (Snapshot, error) {
	var state Snapshot
	raw, err := exec.CommandContext(ctx, "ryoku", "wm", "state").Output()
	if err != nil {
		return state, err
	}
	err = json.Unmarshal(raw, &state)
	return state, err
}
