package ui

import "testing"

func TestToggleSelectMode(t *testing.T) {
	a := newTestApp(t)

	if a.selectMode {
		t.Fatal("select mode should start disabled")
	}

	if cmd := a.toggleSelectMode(); cmd == nil {
		t.Error("enabling select mode should return a command")
	}
	if !a.selectMode {
		t.Error("select mode not enabled after toggle")
	}

	if cmd := a.toggleSelectMode(); cmd == nil {
		t.Error("disabling select mode should return a command")
	}
	if a.selectMode {
		t.Error("select mode not disabled after second toggle")
	}
}

func TestSelectModeReenabledByStateTransitions(t *testing.T) {
	a := newTestApp(t)
	a.toggleSelectMode()
	if !a.selectMode {
		t.Fatal("select mode not enabled")
	}

	if cmd := a.enableMouse(); cmd == nil {
		t.Error("enableMouse should return a command when in select mode")
	}
	if a.selectMode {
		t.Error("enableMouse did not clear select mode")
	}

	if cmd := a.enableMouse(); cmd != nil {
		t.Error("enableMouse should be a no-op when already enabled")
	}
}
