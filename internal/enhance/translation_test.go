package enhance

import (
	"strings"
	"testing"

	"github.com/watzon/sayso/internal/config"
	"github.com/watzon/sayso/internal/store"
)

func TestTranslationTextPipeline(t *testing.T) {
	st := builtin(TranslateEnglishID)
	model := &fakeEnhancer{replies: []func() (Response, error){okReply("Can we meet today?")}}
	p := TextPipeline{Style: &st, Enhancer: model, BasePrompt: "Ordinary cleanup rules"}
	for _, text := range []string{"Can we meet today?", "API v2.1 — 3 PM", "🎤"} {
		out := p.RunStyle(text, nil)
		if out.Text != text || out.Enhance.Result != store.EnhanceNotUsed || len(model.seen) != 0 {
			t.Fatalf("unexpected translation for %q: %+v", text, out)
		}
	}
	out := p.RunStyle("Can we今天見面。", nil)
	if out.Text != "Can we meet today?" || len(model.seen) != 1 {
		t.Fatal(out)
	}
	req := model.seen[0]
	if req.Transcript != "Can we今天見面" || !strings.Contains(req.SystemPrompt, st.Prompt) || strings.Contains(req.SystemPrompt, p.BasePrompt) {
		t.Fatalf("translation request: %+v", req)
	}
	normal := builtin("clean")
	if normal.SkipTranslation("English") {
		t.Fatal("bypass must be limited to the translation style")
	}
}

func TestTranslationNeedsAPromptModel(t *testing.T) {
	st := builtin(TranslateEnglishID)
	for _, kind := range []config.ProviderKind{config.KindCleanupModel, config.KindACP, config.KindOpenAICompatible} {
		if st.RunPlanOn(config.Provider{Kind: kind}).Kind != PlanNothing {
			t.Errorf("unexpected translation with %s and no model", kind)
		}
	}
	for _, kind := range []config.ProviderKind{config.KindAppleIntelligence, config.KindClaudeCLI, config.KindChatGPT} {
		if st.RunPlanOn(config.Provider{Kind: kind}).Kind != PlanPrompt {
			t.Errorf("expected prompt for %s", kind)
		}
	}
}
