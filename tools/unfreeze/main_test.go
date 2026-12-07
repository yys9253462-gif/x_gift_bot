package main

import (
	"testing"

	"xgift/internal/checkout"
)

func TestUnfreezeRecordSafetyAndReset(t *testing.T) {
	// 1. 非 creating 状态拒绝
	rec := &checkout.Record{Status: "created"}
	if _, _, err := unfreezeRecord(rec, false); err == nil {
		t.Fatal("预期非 creating 状态返回错误，但实际放行")
	}

	// 2. 任意付款证据字段存在均必须拒绝
	evidenceCases := []struct {
		name string
		rec  checkout.Record
	}{
		{"含SessionID", checkout.Record{Status: "creating", SessionID: "cs_live_abc"}},
		{"含URL", checkout.Record{Status: "creating", URL: "https://checkout.stripe.com/c/pay/cs_live_abc"}},
		{"含PaymentMethod", checkout.Record{Status: "creating", PaymentMethod: "pm_1"}},
		{"含ConfirmParameters", checkout.Record{Status: "creating", ConfirmParameters: "a=1"}},
		{"含ConfirmKey", checkout.Record{Status: "creating", ConfirmKey: "k1"}},
		{"含SubmittedAt", checkout.Record{Status: "creating", SubmittedAt: 1700000000}},
		{"含PreflightSaved", checkout.Record{Status: "creating", PreflightSaved: true}},
	}
	for _, tc := range evidenceCases {
		r := tc.rec
		if _, _, err := unfreezeRecord(&r, true); err == nil {
			t.Fatalf("用例 %s 含付款证据却未被拒绝", tc.name)
		}
	}

	// 3. 恢复次数达上限且未传 --reset-budget 必须拒绝
	budgetFull := &checkout.Record{Status: "creating", RecoveryAttempts: 3, LinkBlocked: true}
	if _, _, err := unfreezeRecord(budgetFull, false); err == nil {
		t.Fatal("预期预算耗尽未加 --reset-budget 时被拒绝")
	}

	// 4. 加 --reset-budget 时安全解除阻塞并清零计数
	changed, _, err := unfreezeRecord(budgetFull, true)
	if err != nil || !changed {
		t.Fatalf("预期 --reset-budget 成功解冻，实际 changed=%v err=%v", changed, err)
	}
	if budgetFull.LinkBlocked || budgetFull.ManualRecovery || budgetFull.RecoveryAttempts != 0 || budgetFull.ReplacementCount != 0 {
		t.Fatalf("解冻后状态未清空: %+v", budgetFull)
	}

	// 5. 无阻塞标记时返回无变更、无报错
	clean := &checkout.Record{Status: "creating"}
	changed, _, err = unfreezeRecord(clean, false)
	if err != nil || changed {
		t.Fatalf("无阻塞订单应返回 changed=false, err=nil，实际 changed=%v err=%v", changed, err)
	}
}
