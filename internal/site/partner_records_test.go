package site

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// 开通记录页默认只列成功记录，且 gift- 前缀（后台手动）要标出来源。
func TestPartnerRecordsDefaultsToSucceeded(t *testing.T) {
	s := provisionFixture(t)
	if _, err := s.db.Exec(`INSERT INTO partner_provisions(order_id,username,months,status,message,created,updated)
		VALUES(?,?,?,?,?,?,?)`, "shop-1", "alice", 3, "succeeded", "商城订单", 100, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO partner_provisions(order_id,username,months,status,message,created,updated)
		VALUES(?,?,?,?,?,?,?)`, "gift-gift-abc", "bob", 6, "succeeded", "后台手动赠送", 200, 200); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO partner_provisions(order_id,username,months,status,message,created,updated)
		VALUES(?,?,?,?,?,?,?)`, "shop-2", "carol", 3, "failed", "失败留着对账", 300, 300); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/admin/partner/records", nil)
	s.partnerRecords(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d", w.Code)
	}
	var d map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if d["status"] != "succeeded" {
		t.Fatalf("default status=%v, want succeeded", d["status"])
	}
	recs, _ := d["records"].([]any)
	if len(recs) != 2 {
		t.Fatalf("records=%d, want 2 (failed excluded by default)", len(recs))
	}
	if d["total"].(float64) != 2 {
		t.Fatalf("total=%v, want 2", d["total"])
	}
	// 倒序 + 来源标注
	first, _ := recs[0].(map[string]any)
	if first["order_id"] != "gift-gift-abc" || first["source"] != "admin-gift" {
		t.Fatalf("newest record=%v, want gift- order tagged admin-gift", first)
	}
	second, _ := recs[1].(map[string]any)
	if second["source"] != "shop-api" {
		t.Fatalf("shop order source=%v, want shop-api", second["source"])
	}
}

// ?status= 必须能看全部（对账场景）。
func TestPartnerRecordsHonoursStatusFilter(t *testing.T) {
	s := provisionFixture(t)
	for _, st := range []string{"succeeded", "failed", "review"} {
		if _, err := s.db.Exec(`INSERT INTO partner_provisions(order_id,username,months,status,message,created,updated)
			VALUES(?,?,?,?,?,?,?)`, "o-"+st, "u", 3, st, "", 1, 1); err != nil {
			t.Fatal(err)
		}
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/admin/partner/records?status=failed", nil)
	s.partnerRecords(w, r)
	var d map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	recs, _ := d["records"].([]any)
	if len(recs) != 1 {
		t.Fatalf("records=%d, want 1 failed", len(recs))
	}
}
