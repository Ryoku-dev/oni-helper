package helper

import (
	"context"

	"ryoku/oni/internal/settings"
	"ryoku/oni/wire"
)

// Status says whether a quick action can be answered now and, when it
// cannot, why in one sentence and the one thing that fixes it.
func (s *Service) Status(ctx context.Context) wire.HelperStatus {
	set := s.settings()
	st := wire.HelperStatus{On: set.On, Model: set.ModelQuick, Browsers: []wire.HelperBrowser{}}
	if st.Model == "" {
		st.Model = "Auto"
	}
	st.Why, st.Fix, st.FixAction = s.blocked(set, set.ModelQuick)
	st.Ready = st.Why == ""
	if set.On && s.o.Browsers != nil {
		if list := s.o.Browsers(ctx); list != nil {
			st.Browsers = list
		}
	}
	return st
}

// blocked is why model cannot answer for the helper now, what to do about
// it and the fix's id; all empty when it can.
func (s *Service) blocked(set settings.Helper, model string) (why, fix, action string) {
	if !set.On {
		return "Oni Helper is off.", "Enable Oni Helper.", wire.HelperFixHelper
	}
	gs := s.o.Gate.Status()
	if !gs.On {
		return "The model server is off.", "Start the model server.", wire.HelperFixGate
	}
	problem := s.o.Gate.Usable(model)
	switch {
	case problem == "":
		return "", "", ""
	case model != "":
		return problem, "Choose the configured model.", wire.HelperFixModel
	case gs.KuraLocked:
		return "Kura is locked, so the Gate cannot use the providers that need a key.", "Unlock Kura.", wire.HelperFixKuraUnlock
	}
	return problem, "Check your Oni Helper model settings.", wire.HelperFixProvider
}
