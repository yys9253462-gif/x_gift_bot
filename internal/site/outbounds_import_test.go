package site

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicSubscriptionURLRejectsLocalAndMalformedTargets(t *testing.T) {
	for _, raw := range []string{"file:///etc/passwd", "http://127.0.0.1/sub", "http://169.254.169.254/latest/meta-data", "http://user:pass@example.com/sub", "http://192.168.1.2/sub"} {
		if _, err := publicSubscriptionURL(context.Background(), raw); err == nil {
			t.Errorf("accepted unsafe subscription URL %q", raw)
		}
	}
}

func TestPublicSubscriptionURLAcceptsPublicLiteral(t *testing.T) {
	u, err := publicSubscriptionURL(context.Background(), "https://1.1.1.1:443/subscribe")
	if err != nil {
		t.Fatal(err)
	}
	if u.Hostname() != "1.1.1.1" {
		t.Fatalf("hostname=%q", u.Hostname())
	}
}

func TestImportOutboundSubscriptionRequiresJSONAndRejectsBadURL(t *testing.T) {
	s := &server{}
	r := httptest.NewRequest(http.MethodPost, "/api/admin/settings/outbounds/import-subscription", strings.NewReader(`{"url":"http://127.0.0.1/"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.importOutboundSubscription(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestImportedVMessTLSIsPreserved(t *testing.T) {
	obj, err := buildOutbound(outboundNodeForm{Type: "vmess", Tag: "vmess-test", Server: "proxy.example", Port: "443", UUID: "11111111-1111-1111-1111-111111111111", TLS: true, SNI: "cdn.example"})
	if err != nil {
		t.Fatal(err)
	}
	tls, ok := obj["tls"].(map[string]any)
	if !ok || tls["enabled"] != true || tls["server_name"] != "cdn.example" {
		t.Fatalf("TLS settings lost: %#v", obj["tls"])
	}
}
