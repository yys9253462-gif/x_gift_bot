package site

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func insertAdminDeleteCode(t *testing.T, s *server, id, status, username string) {
	t.Helper()
	_, err := s.db.Exec("INSERT INTO codes(id,hash,hint,batch,months,status,username,created,updated,copyable) VALUES(?,?,?,?,?,?,?,?,?,1)", id, strings.Repeat("a", 64), "12345678", "test", 3, status, username, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
}

func deleteAdminCode(s *server, id string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "/api/admin/code/delete", strings.NewReader(`{"id":"`+id+`"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.deleteCode(w, r)
	return w
}

func TestAdminDeleteUnusedCodeRemovesDatabaseAndVault(t *testing.T) {
	s := partnerFixture(t)
	id := strings.Repeat("a", 32)
	insertAdminDeleteCode(t, s, id, "active", "")
	if err := s.vault.Put("redemption:"+id, []byte("XG-test-secret")); err != nil {
		t.Fatal(err)
	}
	w := deleteAdminCode(s, id)
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var count int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM codes WHERE id=?", id).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("code row remains: %d", count)
	}
	if _, err := s.vault.Get("redemption:" + id); err == nil {
		t.Fatal("vault record remains")
	}
}

func TestAdminDeletePreservesUsedAndPartnerIssuedCodes(t *testing.T) {
	t.Run("redeemed", func(t *testing.T) {
		s := partnerFixture(t)
		id := strings.Repeat("b", 32)
		insertAdminDeleteCode(t, s, id, "succeeded", "recipient")
		w := deleteAdminCode(s, id)
		if w.Code != 409 {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
		var count int
		if err := s.db.QueryRow("SELECT COUNT(*) FROM codes WHERE id=?", id).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("redeemed code deleted: count=%d", count)
		}
	})
	t.Run("partner ledger", func(t *testing.T) {
		s := partnerFixture(t)
		id := strings.Repeat("c", 32)
		insertAdminDeleteCode(t, s, id, "active", "")
		if _, err := s.db.Exec("INSERT INTO partner_orders(order_id,code_id,created) VALUES('order-1',?,1)", id); err != nil {
			t.Fatal(err)
		}
		w := deleteAdminCode(s, id)
		if w.Code != 409 {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	})
}
