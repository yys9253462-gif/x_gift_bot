package main

import (
	"strings"
	"testing"

	"xgift/internal/checkout"
)

func TestCanVoidRecordAndSummary(t *testing.T) {
	// 1. 未付款 creating 订单允许作废
	okRec := &checkout.Record{
		Username:         "alice",
		Status:           "creating",
		RecoveryAttempts: 1,
		ReplacementCount: 2,
		Months:           3,
	}
	if err := canVoidRecord(okRec); err != nil {
		t.Fatalf("未付款 creating 订单应允许作废，实际报错: %v", err)
	}
	summary := formatOrderSummary(okRec)
	for _, want := range []string{"user=@alice", "status=creating", "recovery_attempts=1", "replacements=2", "months=3"} {
		if !strings.Contains(summary, want) {
			t.Fatalf("摘要 %q 缺少 %q", summary, want)
		}
	}

	// 2. 已成功或含任意付款证据均必须拒绝
	blocked := []*checkout.Record{
		nil,
		{Status: "succeeded"},
		{Status: "creating", SessionID: "cs_live_1"},
		{Status: "creating", URL: "https://checkout.stripe.com/c/pay/cs_live_1"},
		{Status: "creating", PaymentMethod: "pm_1"},
		{Status: "creating", ConfirmParameters: "x=1"},
		{Status: "creating", ConfirmKey: "ck_1"},
		{Status: "creating", SubmittedAt: 1700000001},
		{Status: "creating", PreflightSaved: true},
	}
	for i, rec := range blocked {
		if err := canVoidRecord(rec); err == nil {
			t.Fatalf("第 %d 条受保护订单未被拒绝作废: %+v", i, rec)
		}
	}
}
