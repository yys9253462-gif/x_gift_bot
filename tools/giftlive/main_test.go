package main

import (
	"strings"
	"testing"

	"xgift/internal/checkout"
)

func TestFormatOrderFailure(t *testing.T) {
	if got := formatOrderFailure(nil); !strings.Contains(got, "<无记录>") {
		t.Fatalf("空记录格式化异常: %q", got)
	}
	rec := &checkout.Record{
		Status:           "declined",
		RecoveryAttempts: 2,
		ReplacementCount: 1,
		SessionID:        "cs_live_test123",
		PaymentMethod:    "pm_test",
		SubmittedAt:      1700000000,
	}
	got := formatOrderFailure(rec)
	for _, want := range []string{
		"status=declined",
		"recovery_attempts=2",
		"replacements=1",
		`session="cs_live_test123"`,
		`payment="pm_test"`,
		"submitted=1700000000",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("输出 %q 缺少预期片段 %q", got, want)
		}
	}
}
