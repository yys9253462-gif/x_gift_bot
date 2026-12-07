package site

import (
	"errors"
	"strings"
	"testing"

	"xgift/internal/checkout"
)

// TestGiftDiagnoseBankAuthentication：2026-10-12 事故回归测试。
// 3DS 挂起时 checkout.go 返回的是裸 errors.New("bank authentication is
// required; use this existing checkout")，此前 giftDiagnose 没有按文本
// 识别这条错误，落进 default 只显示"未归类"，运营完全不知道要人去
// 完成银行验证。这个测试保证该文本必须归因到 payment_action_required。
func TestGiftDiagnoseBankAuthentication(t *testing.T) {
	err := errors.New("bank authentication is required; use this existing checkout")
	d := giftDiagnose(err, 90, "正在核实最终结果")
	if d.Category != "payment_action_required" {
		t.Fatalf("category = %q, want payment_action_required", d.Category)
	}
	if !strings.Contains(d.Summary, "3DS") {
		t.Fatalf("summary = %q, want it to mention 3DS", d.Summary)
	}
	if !strings.Contains(d.Hint, "打开") {
		t.Fatalf("hint = %q, want it to tell the operator to open the checkout link", d.Hint)
	}
}

// TestGiftDiagnoseBankAuthenticationNotDeclined：这条错误绝不能被归成
// "付款被拒"——钱没被拒，是在等人做 3DS。归因错误会让运营白换一张卡。
func TestGiftDiagnoseBankAuthenticationNotDeclined(t *testing.T) {
	err := errors.New("bank authentication is required; use this existing checkout")
	d := giftDiagnose(err, 90, "正在核实最终结果")
	if d.Category == "payment_declined" {
		t.Fatal("bank authentication must not be diagnosed as a decline")
	}
}

// TestGiftFailSurfacesCheckoutURL：requires_action 失败时，失败卡片必须
// 带上 Stripe 付款链接（结构字段 + Hint 文本两路），否则运营只能看到
// "赠送未完成"，不知道该干什么。
func TestGiftFailSurfacesCheckoutURL(t *testing.T) {
	task := &giftTask{ID: "gift-test", State: "running"}
	rec := &checkout.Record{
		Username:      "possibilit62530",
		RecipientID:   "1914522591639035905",
		Months:        3,
		Status:        "requires_action",
		SessionID:     "cs_live_test",
		PaymentMethod: "pm_test",
		SubmittedAt:   1791811858,
		URL:           "https://checkout.stripe.com/c/pay/cs_live_test",
	}
	d := giftDiagnose(errors.New("bank authentication is required; use this existing checkout"), 90, "核实")
	giftFail(task, d, rec)

	if task.State != "failed" {
		t.Fatalf("state = %q, want failed", task.State)
	}
	if task.Stage.CheckoutURL != rec.URL {
		t.Fatalf("stage.checkout_url = %q, want %q", task.Stage.CheckoutURL, rec.URL)
	}
	if task.CheckoutURL != rec.URL {
		t.Fatalf("task.checkout_url = %q, want %q", task.CheckoutURL, rec.URL)
	}
	if !strings.Contains(task.Stage.Hint, rec.URL) {
		t.Fatalf("hint does not carry the checkout URL; old frontends must still see it")
	}
	if !strings.Contains(task.Stage.Message, "3DS") {
		t.Fatalf("stage message = %q, want it to say 3DS is pending", task.Stage.Message)
	}
}

// 反向对照：没有付款证据的失败不得携带 checkout_url，避免误导运营去点
// 一个根本不存在/不相关的链接。
func TestGiftFailNoURLWithoutPaymentEvidence(t *testing.T) {
	task := &giftTask{ID: "gift-test2", State: "running"}
	rec := &checkout.Record{Username: "someone", Status: "creating"}
	giftFail(task, giftDiagnose(errors.New("boom"), 25, "核对"), rec)
	if task.Stage.CheckoutURL != "" || task.CheckoutURL != "" {
		t.Fatal("no payment evidence means no checkout URL must be surfaced")
	}
}
