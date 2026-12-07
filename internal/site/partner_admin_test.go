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

// 面板数据接口的哨兵测试：明文字段永远不许出现。
func TestPartnerOverviewNeverLeaksKey(t *testing.T) {
	s := newGiftResetServer(t) // 复用最小 server 夹具（只要 vault）
	// 旋转一把真钥匙，确保 configured=true 且 vault 里确实有东西。
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/admin/settings/partner/rotate", nil)
	s.rotatePartnerKey(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("rotate status=%d", w.Code)
	}
	var rotated map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &rotated); err != nil {
		t.Fatal(err)
	}
	plaintext, _ := rotated["key"].(string)
	if plaintext == "" {
		t.Fatal("rotate must return the plaintext key once")
	}

	// overview 只读：不得包含明文，也不得包含哈希。
	ow := httptest.NewRecorder()
	or := httptest.NewRequest(http.MethodGet, "/api/admin/partner/overview", nil)
	s.partnerOverview(ow, or)
	if ow.Code != http.StatusOK {
		t.Fatalf("overview status=%d", ow.Code)
	}
	body := ow.Body.String()
	if strings.Contains(body, plaintext) {
		t.Fatal("overview must never carry the partner key plaintext")
	}
	if strings.Contains(body, plaintext[8:]) { // 连后 40+ 位 hex 也不给
		t.Fatal("overview must not carry key material beyond the tail")
	}
	var data map[string]any
	if err := json.Unmarshal(ow.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	if data["configured"] != true {
		t.Fatalf("configured=%v, want true", data["configured"])
	}
	if data["key_tail"] == nil || data["key_tail"] == "" {
		t.Fatal("configured key must surface a tail for the operator to recognise")
	}
	// 端点文档必须覆盖全部 6 个对外接口。
	eps, _ := data["endpoints"].([]any)
	if len(eps) != 6 {
		t.Fatalf("endpoints=%d, want 6 (ping/verify/provision/status/fulfill/revoke)", len(eps))
	}
	for _, e := range eps {
		m, _ := e.(map[string]any)
		if m["path"] == nil || m["purpose"] == nil {
			t.Fatal("every endpoint needs path and purpose for the doc table")
		}
	}
}

// 未配置时 overview 不能炸，也不能暗示有钥匙。
func TestPartnerOverviewUnconfigured(t *testing.T) {
	s := newGiftResetServer(t)
	w := httptest.NewRecorder()
	s.partnerOverview(w, httptest.NewRequest(http.MethodGet, "/api/admin/partner/overview", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d", w.Code)
	}
	var data map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	if data["configured"] != false {
		t.Fatalf("configured=%v, want false", data["configured"])
	}
	if data["key_tail"] != "" {
		t.Fatalf("key_tail=%v, want empty", data["key_tail"])
	}
	if rec, _ := data["recent"].([]any); rec == nil || len(rec) != 0 {
		t.Fatalf("recent=%v, want empty list", data["recent"])
	}
}

// 端点清单必须与 site.go 注册的路由一致：改路由忘改文档会被这测试抓住。
func TestPartnerEndpointsMatchRoutes(t *testing.T) {
	src, err := os.ReadFile("site.go")
	if err != nil {
		t.Fatal(err)
	}
	routes := string(src)
	for _, e := range partnerEndpoints() {
		if !strings.Contains(routes, `"`+e.Method+" "+e.Path+`"`) {
			t.Fatalf("endpoint %s %s is not registered in site.go", e.Method, e.Path)
		}
	}
}

// key 状态接口也要给尾号，否则旧面板（rotate 后刷新）认不出钥匙。
func TestPartnerKeyStatusCarriesTail(t *testing.T) {
	s := newGiftResetServer(t)
	// 未配置：false + 空尾号
	w := httptest.NewRecorder()
	s.partnerKeyStatus(w, httptest.NewRequest(http.MethodGet, "/api/admin/settings/partner", nil))
	var d map[string]any
	json.Unmarshal(w.Body.Bytes(), &d)
	if d["configured"] != false || d["tail"] != "" {
		t.Fatalf("unconfigured status=%v", d)
	}
	// 配置后：true + 尾号
	w2 := httptest.NewRecorder()
	s.rotatePartnerKey(w2, httptest.NewRequest(http.MethodPost, "/api/admin/settings/partner/rotate", nil))
	w3 := httptest.NewRecorder()
	s.partnerKeyStatus(w3, httptest.NewRequest(http.MethodGet, "/api/admin/settings/partner", nil))
	var d3 map[string]any
	json.Unmarshal(w3.Body.Bytes(), &d3)
	if d3["configured"] != true || d3["tail"] == nil || d3["tail"] == "" {
		t.Fatalf("configured status must carry tail, got %v", d3)
	}
}

var _ = vault.Open
var _ = filepath.Join
