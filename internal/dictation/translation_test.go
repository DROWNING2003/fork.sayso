package dictation

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/watzon/sayso/internal/config"
	"github.com/watzon/sayso/internal/enhance"
	"github.com/watzon/sayso/internal/store"
)

// The translation server has no default model. Only the style names one.
// Ordinary dictation keeps its own style, provider and model.
func translationRig(t *testing.T, endpoint string) *rig {
	t.Helper()
	ordinary, translation := "ordinary", "translation"
	normalModel, translationModel := "normal", "bilingual"
	r := newRig(t, func(c *config.Config) {
		c.AI.Enabled = true
		c.AI.ActiveStyle = enhance.RawStyleID
		c.AI.DefaultProvider = &ordinary
		c.AI.Providers = []config.Provider{
			{ID: ordinary, Kind: config.KindOpenAICompatible, Model: &normalModel},
			{ID: translation, Kind: config.KindOpenAICompatible, Name: "Translator", BaseURL: endpoint},
		}
	})
	lib := enhance.LoadStyles(t.TempDir())
	st, ok := lib.Get(enhance.TranslateEnglishID)
	if !ok {
		t.Fatal("missing translation style")
	}
	st.Provider, st.Model = &translation, &translationModel
	r.c.d.Styles = func() *enhance.StyleLibrary { return lib }
	r.c.d.Vocabulary = func() []string { return []string{"Friday", "UnrelatedPrivateTerm"} }
	return r
}

func (r *rig) recordText(t *testing.T, transcript string, start, stop func()) {
	t.Helper()
	r.eng.mu.Lock()
	r.eng.text = transcript
	r.eng.mu.Unlock()
	start()
	// The controller publishes Recording before opening the device.
	ready := make(chan struct{})
	r.c.do(func() { close(ready) })
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("recording did not start")
	}
	if st := r.c.State(); st.Kind != StateRecording {
		t.Fatalf("expected recording, got %+v", st)
	}
	r.audio.speak(16000)
	stop()
}

func (r *rig) savedDictation(t *testing.T) store.HistoryEntry {
	t.Helper()
	select {
	case <-r.history.saved:
	case <-time.After(5 * time.Second):
		t.Fatalf("dictation was not saved, state %+v", r.c.State())
	}
	r.history.mu.Lock()
	defer r.history.mu.Unlock()
	return r.history.entries[len(r.history.entries)-1]
}

func TestTranslationDictation(t *testing.T) {
	const mixed = "Can we 把会议推迟到 Friday?"
	const meeting = "Can we postpone the meeting until Friday?"
	const api = "请在 3 点前检查 API v2"
	const check = "Please check API v2 before 3 o'clock."
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(req.Body)
		var payload struct {
			Model    string
			Messages []struct{ Role, Content string }
		}
		if err := json.Unmarshal(body, &payload); err != nil || payload.Model != "bilingual" || len(payload.Messages) != 2 {
			t.Errorf("bad request: %s", body)
			w.WriteHeader(500)
			return
		}
		for _, extra := range []string{"audio", "example.com", "Notes", "UnrelatedPrivateTerm", "Rules for all styles"} {
			if strings.Contains(string(body), extra) {
				t.Errorf("unexpected context %q in %s", extra, body)
			}
		}
		system, user := payload.Messages[0], payload.Messages[1]
		if system.Role != "system" || user.Role != "user" {
			t.Errorf("unexpected roles: %+v", payload.Messages)
		}
		var translation string
		switch user.Content {
		case enhance.UserMessage(mixed):
			translation = meeting
			if !strings.Contains(system.Content, "Friday") {
				t.Error("missing matched vocabulary")
			}
		case enhance.UserMessage(api):
			translation = check
		default:
			t.Errorf("unexpected translation request: %q", user.Content)
		}
		content, _ := json.Marshal(map[string]string{"text": translation})
		fmt.Fprintf(w, `{"choices":[{"message":{"content":%q}}]}`, string(content))
	}))
	defer server.Close()
	r := translationRig(t, server.URL+"/v1")
	key := func() { r.c.PickStyle(enhance.TranslateEnglishID) }
	var inserted []string
	for _, tc := range []struct {
		input, want string
		calls       int32
	}{
		{mixed, meeting, 1},
		{api, check, 2},
		{"Keep API v2 as-is.", "Keep API v2 as-is.", 2},
		{"普通听写", "普通听写", 2},
	} {
		press, id := key, enhance.TranslateEnglishID
		if tc.input == "普通听写" {
			press, id = r.c.Toggle, enhance.RawStyleID
		}
		r.recordText(t, tc.input, press, press)
		e := r.savedDictation(t)
		if e.Transcript != tc.input || e.FinalText != tc.want || e.StyleID != id || r.c.LastText() != tc.want || calls.Load() != tc.calls {
			t.Fatalf("after %q: got %q in style %q after %d requests", e.Transcript, e.FinalText, e.StyleID, calls.Load())
		}
		inserted = append(inserted, r.cfg.Insertion.TextToInsert(tc.want))
	}
	r.ins.mu.Lock()
	defer r.ins.mu.Unlock()
	if !slices.Equal(r.ins.texts, inserted) || r.cfg.AI.ActiveStyle != enhance.RawStyleID || *r.cfg.AI.DefaultProvider != "ordinary" {
		t.Fatalf("insertions %q, AI %+v", r.ins.texts, r.cfg.AI)
	}
}

func TestTranslationFailureRestoresTranscript(t *testing.T) {
	for _, failure := range []string{"timeout", "http"} {
		t.Run(failure, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if failure == "timeout" {
					time.Sleep(150 * time.Millisecond)
				}
				w.WriteHeader(http.StatusServiceUnavailable)
			}))
			defer server.Close()
			r := translationRig(t, server.URL)
			if failure == "timeout" {
				r.cfg.AI.HTTPTimeoutMs = 50
			}
			key := func() { r.c.PickStyle(enhance.TranslateEnglishID) }
			const raw = "请在 3 点前检查 API v2"
			r.recordText(t, raw, r.c.Toggle, key)
			e := r.savedDictation(t)
			n := r.obs.waitFor(t, "done").Notice
			if n.Kind != NoticeInsertedRaw || n.Message != "overlay.translation_failed" || !strings.Contains(n.Reason, "overlay.style_error."+failure) || !strings.Contains(n.Reason, "Translator") {
				t.Fatalf("missing failure notice: %+v", n)
			}
			if e.Enhance.Result != store.EnhanceFailed || e.Transcript != raw || e.FinalText != raw || r.c.LastText() != raw {
				t.Fatalf("lost transcript: %+v", e)
			}
			r.ins.mu.Lock()
			defer r.ins.mu.Unlock()
			if !slices.Equal(r.ins.texts, []string{r.cfg.Insertion.TextToInsert(raw)}) {
				t.Fatal(r.ins.texts)
			}
		})
	}
}

type lateTranslation struct {
	started chan context.Context
	reply   chan struct{}
}

func (m lateTranslation) Run(j StyleJob) enhance.PipelineOutput {
	m.started <- j.Context
	<-m.reply
	return enhance.PipelineOutput{Text: "Late translation", Enhance: store.EnhanceOutcome{Result: store.EnhanceApplied}}
}

func TestTranslationCancelledBeforeReply(t *testing.T) {
	r := translationRig(t, "")
	m := lateTranslation{make(chan context.Context, 1), make(chan struct{})}
	r.c.d.Styler = m
	key := func() { r.c.PickStyle(enhance.TranslateEnglishID) }
	r.recordText(t, "不要写入", key, key)
	var ctx context.Context
	select {
	case ctx = <-m.started:
	case <-time.After(5 * time.Second):
		t.Fatal("no translation request")
	}
	key() // Press again while the translation is in flight.
	r.obs.waitFor(t, "cancelled")
	close(m.reply)
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("controller did not discard the late reply")
	}
	if r.c.LastText() != "" || r.history.count() != 0 || r.c.State().Notice.Kind != NoticeCancelled {
		t.Fatal("late result changed the cancelled session")
	}
	r.recordText(t, "普通听写", r.c.Toggle, r.c.Toggle)
	if e := r.savedDictation(t); e.StyleID != enhance.RawStyleID || e.FinalText != "普通听写" {
		t.Fatalf("next dictation: %+v", e)
	}
	r.ins.mu.Lock()
	defer r.ins.mu.Unlock()
	if !slices.Equal(r.ins.texts, []string{r.cfg.Insertion.TextToInsert("普通听写")}) {
		t.Fatal(r.ins.texts)
	}
}

func TestTranslationWithoutProviderDoesNotArmNextRecording(t *testing.T) {
	r := translationRig(t, "")
	r.cfg.AI.Providers = r.cfg.AI.Providers[:1] // only the ordinary provider remains
	r.c.PickStyle(enhance.TranslateEnglishID)
	r.recordText(t, "默认听写", r.c.Toggle, r.c.Toggle)
	if e := r.savedDictation(t); e.StyleID != enhance.RawStyleID || e.FinalText != "默认听写" {
		t.Fatalf("changed next recording: %+v", e)
	}
	r.obs.mu.Lock()
	defer r.obs.mu.Unlock()
	if len(r.obs.notices) != 1 || r.obs.notices[0].Key != "overlay.notice.translation_setup" {
		t.Fatalf("setup notice: %+v", r.obs.notices)
	}
}
