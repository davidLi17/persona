package assistant

import (
	"github.com/nwverse/persona/server/internal/assistantwire"
	"testing"
)

func TestApplyModelBindingDoesNotInheritGlobalEffortOnModelOverride(t *testing.T) {
	ctx := t.Context()

	newComponent := func(t *testing.T, purpose string, binding assistantwire.ModelBinding) *Service {
		t.Helper()
		s, _, _ := modelService(t)
		setModel(t, s, purpose, binding)
		return s
	}

	t.Run("same launcher explicit different model omits global default effort", func(t *testing.T) {
		c := newComponent(t, "assistant", assistantwire.ModelBinding{
			Provider: "launcher.agy",
			Model:    "gemini-4-neon-xhigh",
			Effort:   "xhigh",
		})
		params := map[string]any{
			"launcher": "agy",
			"model":    "gemini-4-neon-low",
			"effort":   "",
		}
		if err := c.applyModelBinding(ctx, "assistant", params, false); err != nil {
			t.Fatalf("ApplyModelBinding: %v", err)
		}
		if params["launcher"] != "agy" || params["model"] != "gemini-4-neon-low" {
			t.Fatalf("unexpected launcher/model: %v", params)
		}
		if effort, exists := params["effort"]; exists {
			t.Fatalf("global default effort leaked onto overridden model: effort=%v params=%v", effort, params)
		}
	})

	t.Run("explicit model override without launcher omits global default effort", func(t *testing.T) {
		c := newComponent(t, "assistant", assistantwire.ModelBinding{
			Provider: "launcher.agy",
			Model:    "gemini-4-neon-xhigh",
			Effort:   "xhigh",
		})
		params := map[string]any{
			"model": "gemini-4-neon-low",
		}
		if err := c.applyModelBinding(ctx, "assistant", params, false); err != nil {
			t.Fatalf("ApplyModelBinding: %v", err)
		}
		if params["launcher"] != "agy" || params["model"] != "gemini-4-neon-low" {
			t.Fatalf("unexpected launcher/model: %v", params)
		}
		if effort, exists := params["effort"]; exists {
			t.Fatalf("global default effort leaked when launcher omitted: effort=%v params=%v", effort, params)
		}
	})

	t.Run("explicit model override when global default model is empty omits global default effort", func(t *testing.T) {
		c := newComponent(t, "assistant", assistantwire.ModelBinding{
			Provider: "launcher.agy",
			Model:    "",
			Effort:   "xhigh",
		})
		params := map[string]any{
			"launcher": "agy",
			"model":    "gemini-4-neon-low",
			"effort":   "",
		}
		if err := c.applyModelBinding(ctx, "assistant", params, false); err != nil {
			t.Fatalf("ApplyModelBinding: %v", err)
		}
		if params["launcher"] != "agy" || params["model"] != "gemini-4-neon-low" {
			t.Fatalf("unexpected launcher/model: %v", params)
		}
		if effort, exists := params["effort"]; exists {
			t.Fatalf("global default effort leaked onto explicit model when default model empty: effort=%v params=%v", effort, params)
		}
	})

	t.Run("same launcher without model override keeps global default effort", func(t *testing.T) {
		c := newComponent(t, "assistant", assistantwire.ModelBinding{
			Provider: "launcher.agy",
			Model:    "gemini-4-neon-xhigh",
			Effort:   "xhigh",
		})
		params := map[string]any{
			"launcher": "agy",
			"effort":   "",
		}
		if err := c.applyModelBinding(ctx, "assistant", params, false); err != nil {
			t.Fatalf("ApplyModelBinding: %v", err)
		}
		if params["launcher"] != "agy" || params["model"] != "gemini-4-neon-xhigh" || params["effort"] != "xhigh" {
			t.Fatalf("same-launcher default inheritance broke: %v", params)
		}
	})

	t.Run("same launcher and same model as global default keeps global default effort", func(t *testing.T) {
		c := newComponent(t, "assistant", assistantwire.ModelBinding{
			Provider: "launcher.agy",
			Model:    "gemini-4-neon-xhigh",
			Effort:   "xhigh",
		})
		params := map[string]any{
			"launcher": "agy",
			"model":    "gemini-4-neon-xhigh",
			"effort":   "",
		}
		if err := c.applyModelBinding(ctx, "assistant", params, false); err != nil {
			t.Fatalf("ApplyModelBinding: %v", err)
		}
		if params["launcher"] != "agy" || params["model"] != "gemini-4-neon-xhigh" || params["effort"] != "xhigh" {
			t.Fatalf("same-model default effort inheritance broke: %v", params)
		}
	})

	t.Run("explicit effort wins on overridden model", func(t *testing.T) {
		c := newComponent(t, "assistant", assistantwire.ModelBinding{
			Provider: "launcher.agy",
			Model:    "gemini-4-neon-xhigh",
			Effort:   "xhigh",
		})
		params := map[string]any{
			"launcher": "agy",
			"model":    "gemini-4-neon-low",
			"effort":   "low",
		}
		if err := c.applyModelBinding(ctx, "assistant", params, false); err != nil {
			t.Fatalf("ApplyModelBinding: %v", err)
		}
		if params["launcher"] != "agy" || params["model"] != "gemini-4-neon-low" || params["effort"] != "low" {
			t.Fatalf("explicit effort lost: %v", params)
		}
	})

	t.Run("launcherDefaultModel clears model without breaking explicit effort", func(t *testing.T) {
		c := newComponent(t, "assistant", assistantwire.ModelBinding{
			Provider: "launcher.agy",
			Model:    "gemini-4-neon-xhigh",
			Effort:   "xhigh",
		})
		params := map[string]any{
			"launcher": "agy",
			"effort":   "medium",
		}
		if err := c.applyModelBinding(ctx, "assistant", params, true); err != nil {
			t.Fatalf("ApplyModelBinding: %v", err)
		}
		if params["launcher"] != "agy" || params["model"] != nil || params["effort"] != "medium" {
			t.Fatalf("launcherDefaultModel semantics changed: %v", params)
		}
	})
}
