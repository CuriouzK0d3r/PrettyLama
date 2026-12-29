package ui

import (
	"strings"
	"testing"

	"github.com/CuriouzK0d3r/PrettyLama/ollama"
)

func TestPreferModelOpensNamedModel(t *testing.T) {
	a := newTestApp(t)
	a.cfg.LastModel = "llama3.2"
	a.PreferModel("Qwen3") // case-insensitive, tag optional
	a.Update(modelListMsg{models: []ollama.Model{{Name: "llama3.2:latest"}, {Name: "qwen3:latest"}}})

	if a.chatModel != "qwen3" {
		t.Fatalf("chatModel = %q, want qwen3 (the --model choice beats last_model)", a.chatModel)
	}
	if a.preferredModel != "" {
		t.Error("preferredModel should be consumed by the first load")
	}
}

func TestPreferModelUnknownFallsBackToPicker(t *testing.T) {
	a := newTestApp(t)
	a.cfg.LastModel = "llama3.2"
	a.PreferModel("nope")
	a.Update(modelListMsg{models: []ollama.Model{{Name: "llama3.2:latest"}}})

	if a.state != stateModelPicker {
		t.Fatalf("state = %v, want the model picker", a.state)
	}
	if a.chatModel != "" {
		t.Errorf("chatModel = %q; an unknown --model must not silently open last_model", a.chatModel)
	}
	if view := stripANSI(a.renderModelPicker(CurrentTheme)); !strings.Contains(view, "model nope not found") {
		t.Errorf("picker should explain the missing model:\n%s", view)
	}

	a.selectModel(0)
	if a.pickerNotice != "" {
		t.Error("choosing a model should clear the picker notice")
	}
}
