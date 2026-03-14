package i18n

import "testing"

func TestNewSupportsZhAndEn(t *testing.T) {
	for _, input := range []string{"zh", "zh-CN", "en", "en-US"} {
		msgs, err := New(input)
		if err != nil {
			t.Fatalf("new messages for %q: %v", input, err)
		}
		if msgs.Language != "zh" && msgs.Language != "en" {
			t.Fatalf("unexpected normalized language: %q", msgs.Language)
		}
	}
}

func TestNewRejectsUnsupportedLanguage(t *testing.T) {
	if _, err := New("fr"); err == nil {
		t.Fatal("expected unsupported language error")
	}
}

func TestMessagesUseCatalogForParameterizedText(t *testing.T) {
	msgs, err := New("zh")
	if err != nil {
		t.Fatalf("new messages: %v", err)
	}

	if got := msgs.ToolFailed("apply_patch"); got != "工具执行失败: apply_patch" {
		t.Fatalf("unexpected tool failed text: %q", got)
	}
	if got := msgs.FailureReason("decode args"); got != "原因: decode args" {
		t.Fatalf("unexpected failure reason: %q", got)
	}
}
