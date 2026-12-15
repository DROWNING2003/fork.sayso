package ui

import (
	"testing"

	mu "github.com/egoist/mygo/ui"

	"github.com/watzon/sayso/internal/config"
	"github.com/watzon/sayso/internal/dictation"
	"github.com/watzon/sayso/internal/enhance"
	"github.com/watzon/sayso/internal/i18n"
	"github.com/watzon/sayso/internal/platform"
)

func TestTranslationStyleShortcutAndModel(t *testing.T) {
	const id = enhance.TranslateEnglishID
	e := routeEnv(t)
	e.a.cfg.AI.ActiveStyle = "clean"
	e.a.cfg.StyleHotkeys.Set("clean", ptr(config.MustHotkey("ctrl+opt+c")))
	spy := &spyHotkeys{}
	e.a.d.Platform = &platform.Services{Hotkeys: spy}
	withLister(e, &fakeLister{lists: map[string][]enhance.ModelChoice{
		"ollama": {{ID: "qwen3", Name: "Qwen 3"}},
	}})
	e.a.SetLanguage("zh-CN")
	e.a.SetPage(PageStyles)
	tt := mu.NewTester(e.a.HubView, HubWidth, 1080)
	tt.Frame()
	if !tt.HasText("译成英文") || !e.a.keys["styles.edit."+id] {
		t.Fatalf("missing translation row or edit button: %q", tt.Texts())
	}
	pressLast(t, tt, i18n.T("styles.edit"))
	tt.Frame()
	d := &e.a.sty.draft
	if d.id != id || d.hotkey != nil || d.useBase || d.name != "译成英文" || d.desc != i18n.T("styles.builtin."+id+".description") {
		t.Fatalf("unexpected initial translation draft: %+v", d)
	}
	cloud := i18n.T("settings.providers.subtitle")
	if !tt.HasText(cloud) || !tt.HasText(i18n.T("styles.editor.translation_shortcut")) {
		t.Fatalf("no cloud disclosure or English bypass hint: %q", tt.Texts())
	}

	press(t, tt, i18n.T("settings.common.record_key"))
	tt.Frame()
	tt.Key(mu.Alt, mu.KeyE)
	tt.Frame()
	press(t, tt, i18n.T("styles.editor.provider"))
	tt.Frame()
	press(t, tt, "Ollama")
	tt.Frame()
	if d.provider != "ollama" || tt.HasText(cloud) {
		t.Fatalf("local provider selection: %q, texts %q", d.provider, tt.Texts())
	}
	press(t, tt, trigger(i18n.T("styles.editor.provider_model_with", "model", "llama3")))
	tt.Frame()
	press(t, tt, "Qwen 3")
	tt.Frame()
	press(t, tt, i18n.T("styles.save"))
	tt.Frame()
	hk := config.MustHotkey("opt+e")
	if e.a.sty.editing || len(spy.configs) == 0 || spy.configs[len(spy.configs)-1].StyleHotkeys[id] != hk.String() {
		t.Fatalf("shortcut not applied on save: %v (%v)", spy.configs, e.a.sty.err)
	}

	loaded, err := config.Load(e.paths.ConfigFile())
	if err != nil {
		t.Fatal(err)
	}
	deps := e.a.d
	deps.Config = loaded.Config
	a := New(deps)
	got := HotkeyConfig(a.Config())
	if got.StyleHotkeys[id] != hk.String() || got.StyleHotkeys["clean"] != config.MustHotkey("ctrl+opt+c").String() || got.Toggle != config.ToggleDefault().String() {
		t.Fatalf("reloaded hotkeys: %+v", got)
	}
	if a.ActiveStyle() != "clean" || !a.cfg.AI.Enabled || derefOr(a.cfg.AI.DefaultProvider, "") != "claude-code" {
		t.Fatalf("changed default AI settings: %+v", a.cfg.AI)
	}
	for provider, model := range map[string]string{"claude-code": "sonnet", "ollama": "llama3"} {
		if p, ok := a.cfg.AI.Provider(provider); !ok || p.ModelName() != model {
			t.Errorf("changed %s provider: %+v", provider, p)
		}
	}
	a.SetLanguage("en")
	a.SetPage(PageStyles)
	a.editStyle(a.styleEntry(id))
	tt = mu.NewTester(a.HubView, HubWidth, HubHeight)
	tt.Frame()
	d = &a.sty.draft
	if d.name != "To English" || d.useBase || d.provider != "ollama" || d.model != "qwen3" || d.hotkey == nil || *d.hotkey != hk {
		t.Fatalf("reloaded translation draft: %+v", d)
	}
	if !tt.HasText(i18n.T("styles.route.local", "provider", "Ollama", "model", "qwen3")) {
		t.Fatalf("no saved translation route: %q", tt.Texts())
	}
	a.HandleHotkey(platform.HotkeyEvent{Kind: platform.HotkeyStyle, StyleID: id})
	if e.dict.count("style:"+id) != 1 || a.ActiveStyle() != "clean" {
		t.Fatalf("translation hotkey changed default or missed the controller: %v", e.dict.calls)
	}
}

func TestTranslationFailureNotice(t *testing.T) {
	a := newEnv(t).a
	a.SetLanguage("zh-CN")
	a.cfg.Overlay.Style = config.OverlayPill
	n := dictation.Notice{Kind: dictation.NoticeInsertedRaw, Message: i18n.T("overlay.translation_failed"),
		Reason: i18n.T("overlay.style_error.timeout", "provider", "Qwen", "seconds", 4)}
	a.StateChanged(dictation.State{Kind: dictation.StateShowing, Notice: n})
	tt := overlayTester(a, PillWindowW, PillWindowH)
	if !tt.HasText("翻译失败，已插入原文") || !tt.HasText("Qwen 在 4 秒后超时") {
		t.Fatalf("missing title or details: %q", tt.Texts())
	}
}

func TestTranslationStyleSetup(t *testing.T) {
	e := routeEnv(t)
	e.a.cfg.AI.Enabled = false
	e.a.SetPage(PageStyles)
	e.a.editStyle(e.a.styleEntry(enhance.TranslateEnglishID))
	tt := e.hub(t)
	setup := i18n.T("overlay.notice.translation_setup")
	tt.Frame()
	if !tt.HasText(setup) || e.a.cfg.AI.Enabled {
		t.Fatal("disabled AI should show setup and stay disabled")
	}
	e.a.cfg.AI.Enabled = true
	for _, id := range []string{"missing", "spokenly-cleanup-1"} {
		e.a.sty.draft.provider = id
		tt.Frame()
		if !tt.HasText(setup) {
			t.Errorf("provider %q lacks setup notice", id)
		}
	}
	e.a.sty.draft.provider = "ollama"
	e.a.cfg.AI.Providers[1].Model = nil
	missing := i18n.T("styles.route.needs_model", "provider", "Ollama")
	tt.Frame()
	if !tt.HasText(missing) {
		t.Fatal("an HTTP provider needs a model")
	}
	e.a.sty.draft.model = "qwen3"
	tt.Frame()
	if tt.HasText(setup) || tt.HasText(missing) {
		t.Fatal("a style-specific model is sufficient")
	}
}
