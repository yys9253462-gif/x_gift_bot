package checkout

import (
	"encoding/json"
	"strings"
	"testing"
)

// 把一条订单写进测试 vault。
func putRecord(t *testing.T, v interface{ Put(string, []byte) error }, r *Record) {
	t.Helper()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Put("checkout:"+r.RecipientID, b); err != nil {
		t.Fatal(err)
	}
}

func TestResetFailedGiftClearsStuckCreating(t *testing.T) {
	v := newOpsVault(t)
	putRecord(t, v, &Record{
		Username: "stuckuser", RecipientID: "111", Months: 3,
		Status: "creating", CreationAttempts: 3, CreationRetryable: false,
	})
	cleared, kept, err := ResetFailedGift(v, "StuckUser") // 大小写+@ 也要能吃下
	if err != nil {
		t.Fatal(err)
	}
	if cleared != 1 || len(kept) != 0 {
		t.Fatalf("cleared=%d kept=%v, want cleared=1 kept=0", cleared, kept)
	}
	names, err := v.Names("checkout:")
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 0 {
		t.Fatalf("record still present after reset: %v", names)
	}
}

func TestResetFailedGiftKeepsPaymentEvidence(t *testing.T) {
	v := newOpsVault(t)
	// requires_action：钱在路上，清了重建就是重复扣款。
	putRecord(t, v, &Record{
		Username: "pending3ds", RecipientID: "222", Months: 3,
		Status: "requires_action", SessionID: "cs_live_x", PaymentMethod: "pm_x",
		SubmittedAt: 1791811858, URL: "https://checkout.stripe.com/c/pay/cs_live_x",
	})
	cleared, kept, err := ResetFailedGift(v, "pending3ds")
	if err != nil {
		t.Fatal(err)
	}
	if cleared != 0 {
		t.Fatalf("cleared=%d, want 0 — payment evidence must never be cleared", cleared)
	}
	if len(kept) == 0 || !strings.Contains(kept[0], "3DS") {
		t.Fatalf("kept=%v, want a 3DS explanation", kept)
	}
	names, _ := v.Names("checkout:")
	if len(names) != 1 {
		t.Fatalf("record must survive: %v", names)
	}
}

func TestResetFailedGiftKeepsSucceeded(t *testing.T) {
	v := newOpsVault(t)
	putRecord(t, v, &Record{
		Username: "doneuser", RecipientID: "333", Months: 3,
		Status: "succeeded", SubmittedAt: 1791807687,
	})
	cleared, kept, err := ResetFailedGift(v, "doneuser")
	if err != nil {
		t.Fatal(err)
	}
	if cleared != 0 || len(kept) == 0 {
		t.Fatalf("cleared=%d kept=%v, want 0/1", cleared, kept)
	}
}

func TestResetFailedGiftIgnoresOtherUsernames(t *testing.T) {
	v := newOpsVault(t)
	putRecord(t, v, &Record{Username: "other", RecipientID: "444", Months: 3, Status: "creating"})
	putRecord(t, v, &Record{Username: "target", RecipientID: "555", Months: 3, Status: "creating"})
	cleared, _, err := ResetFailedGift(v, "target")
	if err != nil {
		t.Fatal(err)
	}
	if cleared != 1 {
		t.Fatalf("cleared=%d, want 1", cleared)
	}
	names, _ := v.Names("checkout:")
	if len(names) != 1 || names[0] != "checkout:444" {
		t.Fatalf("only the target's record may be cleared, got %v", names)
	}
}

func TestResetFailedGiftRejectsBadUsername(t *testing.T) {
	v := newOpsVault(t)
	if _, _, err := ResetFailedGift(v, ""); err == nil {
		t.Fatal("empty username must be rejected")
	}
	if _, _, err := ResetFailedGift(v, "no way"); err == nil {
		t.Fatal("username with a space must be rejected")
	}
}

func TestVaultNamesFiltersByPrefix(t *testing.T) {
	v := newOpsVault(t)
	for _, n := range []string{"checkout:1", "checkout:2", "stripe-confirm:1", "cookies"} {
		if err := v.Put(n, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	names, err := v.Names("checkout:")
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names[0] != "checkout:1" || names[1] != "checkout:2" {
		t.Fatalf("names=%v, want the two checkout records sorted", names)
	}
}
