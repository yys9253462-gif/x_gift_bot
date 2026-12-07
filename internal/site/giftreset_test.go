package site

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"xgift/internal/vault"
)

// giftReset 的 handler 级测试：面板按钮点到 HTTP 层的完整行为。
func newGiftResetServer(t *testing.T) *server {
	t.Helper()
	dir := t.TempDir()
	pw := filepath.Join(dir, "password")
	if err := os.WriteFile(pw, []byte(strings.Repeat("p", 32)), 0600); err != nil {
		t.Fatal(err)
	}
	v, err := vault.Open(filepath.Join(dir, "vault.db"), pw, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { v.Close() })
	return &server{vault: v}
}

func putStuckCheckout(t *testing.T, s *server, user, recipient, status string, paymentEvidence bool) {
	t.Helper()
	rec := map[string]any{
		"username": user, "recipient_id": recipient, "months": 3,
		"status": status, "creation_attempts": 3, "creation_retryable": false,
	}
	if paymentEvidence {
		rec["session_id"] = "cs_live_x"
		rec["payment_method"] = "pm_x"
		rec["submitted_at"] = 1791811858
	}
	b, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.vault.Put("checkout:"+recipient, b); err != nil {
		t.Fatal(err)
	}
}

func giftResetPost(t *testing.T, s *server, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/admin/gift/reset", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	s.giftReset(w, r)
	return w
}

// 正主路径：卡死的 creating 订单一键清掉，运营可以重新发起赠送。
func TestGiftResetClearsStuckOrder(t *testing.T) {
	s := newGiftResetServer(t)
	putStuckCheckout(t, s, "stuckuser", "111", "creating", false)

	w := giftResetPost(t, s, `{"username":"@stuckuser"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["cleared"].(float64) != 1 {
		t.Fatalf("cleared=%v, want 1", resp["cleared"])
	}
	if !strings.Contains(resp["message"].(string), "已重置") {
		t.Fatalf("message=%v, want it to say the reset happened", resp["message"])
	}
}

// 反向：有付款证据的 3DS 挂起单绝不清，清了就是给重复扣款开门。
func TestGiftResetKeepsThreeDSOrder(t *testing.T) {
	s := newGiftResetServer(t)
	putStuckCheckout(t, s, "pending3ds", "222", "requires_action", true)

	w := giftResetPost(t, s, `{"username":"pending3ds"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d", w.Code)
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp["cleared"].(float64) != 0 {
		t.Fatalf("cleared=%v, want 0", resp["cleared"])
	}
	kept, _ := resp["kept"].([]any)
	if len(kept) == 0 {
		t.Fatal("kept must explain why the 3DS order was not cleared")
	}
}

// 并发保护：同名任务在跑时拒绝重置。
func TestGiftResetRejectsWhileTaskRunning(t *testing.T) {
	s := newGiftResetServer(t)
	giftMu.Lock()
	giftTasks["gift-running"] = &giftTask{ID: "gift-running", Username: "busyuser", State: "running"}
	giftMu.Unlock()
	defer func() {
		giftMu.Lock()
		delete(giftTasks, "gift-running")
		giftMu.Unlock()
	}()

	w := giftResetPost(t, s, `{"username":"busyuser"}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("status=%d, want 409", w.Code)
	}
}

// 坏用户名必须 400，不能带着脏输入进 vault。
func TestGiftResetRejectsBadUsername(t *testing.T) {
	s := newGiftResetServer(t)
	w := giftResetPost(t, s, `{"username":"no way"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d, want 400", w.Code)
	}
}

// 没有卡死记录时也要给出可操作回复，而不是空结果让运营猜。
func TestGiftResetEmptySaysJustRetry(t *testing.T) {
	s := newGiftResetServer(t)
	w := giftResetPost(t, s, `{"username":"freshuser"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d", w.Code)
	}
	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(resp["message"].(string), "重新发起赠送") {
		t.Fatalf("message=%v, want a clear retry instruction", resp["message"])
	}
}
