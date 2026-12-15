package enhance

import (
	"strings"
	"unicode"

	"github.com/watzon/sayso/internal/config"
	"github.com/watzon/sayso/mobile/core/styles"
)

// TranslateEnglishID identifies the desktop Chinese to English style.
const TranslateEnglishID = "translate-zh-en"

var englishTranslation = styles.Builtin{
	ID: TranslateEnglishID, Name: "To English",
	Description: "Translate Chinese or mixed Chinese and English into English. English passes through unchanged.",
	Prompt: `Translate the whole Chinese or mixed Chinese-English transcript into natural English. Preserve meaning, tone, names, numbers, times, versions and code. Correct speech recognition spacing and punctuation. Use lowercase v for version numbers. End questions with a question mark. Return only the translation.

Can we今天见面 → Can we meet today?
请在五点前更新 SDKV3 → Please update SDK v3 before 5 o'clock.
你能演示一下 CLIV2 吗 → Can you demo CLI v2?`,
}

// SkipTranslation avoids a translation request for text with no Han characters.
// This shortcut is specific to the Chinese to English pair.
func (s *Style) SkipTranslation(text string) bool {
	return s.ID == TranslateEnglishID && !strings.ContainsFunc(text, func(r rune) bool {
		return unicode.Is(unicode.Han, r)
	})
}

// CanTranslateWith checks the effective model without changing the provider
// shared with other styles. Cleanup-only models cannot follow instructions.
func (s *Style) CanTranslateWith(p config.Provider) bool {
	if !s.UsesAI() {
		return false
	}
	switch p.Kind {
	case config.KindOpenAICompatible:
		return !s.NeedsModel(p)
	case config.KindAppleIntelligence, config.KindClaudeCLI, config.KindChatGPT:
		return true
	}
	return false
}
