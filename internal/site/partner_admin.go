package site

// API 对接（partner）后台数据。
//
// 为什么单独一个接口：面板要一次性拿到「凭据状态 + 接口清单 + 对接记录」。
// 前端逐个拼接口既慢，又会把端点清单复制到前端——路由改了文档不会跟着改。
// 端点清单在这里手写是有意的：它本来就是给商城看的文档，与 site.go 的
// mux.HandleFunc("/api/partner/...") 一一对应，改路由时同步改这张表
// （partner_admin_test.go 会拦住不一致）。
import (
	"net/http"
	"strconv"
	"strings"
)

const partnerKeyTailRecord = "partner-key-tail"

// partnerEndpoint 是一条对外接口的文档描述。
type partnerEndpoint struct {
	ID      string         `json:"id"`
	Method  string         `json:"method"`
	Path    string         `json:"path"`
	Purpose string         `json:"purpose"`
	Auth    bool           `json:"auth"`
	Body    map[string]any `json:"body,omitempty"`
	Query   string         `json:"query,omitempty"`
}

// partnerEndpoints 与 site.go 里的 /api/partner/... 注册一一对应。
func partnerEndpoints() []partnerEndpoint {
	return []partnerEndpoint{
		{ID: "ping", Method: "GET", Path: "/api/partner/ping", Purpose: "凭据自检：落配置前确认密钥可用，无任何副作用", Auth: true},
		{ID: "verify", Method: "POST", Path: "/api/partner/verify", Purpose: "只读校验 X 用户名是否真实存在、能否接收赠送", Auth: true,
			Body: map[string]any{"username": "elonmusk"}},
		{ID: "provision", Method: "POST", Path: "/api/partner/provision", Purpose: "按商城订单号触发 Premium 开通（异步长任务，order_id 为幂等锚点）", Auth: true,
			Body: map[string]any{"order_id": "shop-10001", "username": "elonmusk", "months": 3, "reference": "可选：对账备注，≤200 字节"}},
		{ID: "provision-status", Method: "GET", Path: "/api/partner/provision", Purpose: "按订单号轮询开通进度，重复查询不重复开通", Auth: true,
			Query: "order_id"},
		{ID: "fulfill", Method: "POST", Path: "/api/partner/fulfill", Purpose: "按订单号发放兑换码（数据库唯一约束保证幂等，重复请求返回同一枚码）", Auth: true,
			Body: map[string]any{"order_id": "shop-10001", "months": 3}},
		{ID: "revoke", Method: "POST", Path: "/api/partner/revoke", Purpose: "作废已发放的兑换码", Auth: true,
			Body: map[string]any{"order_id": "shop-10001"}},
	}
}

// partnerOverview 只回「是否已配置」与「密钥尾号」；明文只在生成那一刻回显一次。
func (s *server) partnerOverview(w http.ResponseWriter, r *http.Request) {
	configured, tail := s.partnerKeyTail()
	stats := map[string]int{"total": 0, "succeeded": 0, "failed": 0, "processing": 0, "review": 0}
	recent := []map[string]any{}
	if s.db != nil {
		rows, err := s.db.Query(`SELECT order_id,username,months,status,COALESCE(message,''),progress,created,updated
			FROM partner_provisions ORDER BY created DESC LIMIT 20`)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var orderID, username, status, msg string
				var months, progress int
				var created, updated int64
				if err := rows.Scan(&orderID, &username, &months, &status, &msg, &progress, &created, &updated); err != nil {
					continue
				}
				stats["total"]++
				switch status {
				case "succeeded":
					stats["succeeded"]++
				case "failed":
					stats["failed"]++
				case "processing":
					stats["processing"]++
				case "review":
					stats["review"]++
				}
				recent = append(recent, map[string]any{
					"order_id": orderID, "username": username, "months": months,
					"status": status, "message": msg, "progress": progress,
					"created": created, "updated": updated,
				})
			}
		}
	}
	reply(w, 200, map[string]any{
		"configured": configured,
		"key_tail":   tail,
		"base_url":   s.origin,
		"auth":       "Authorization: Bearer <partner key>",
		"plans":      []int{3, 6},
		"endpoints":  partnerEndpoints(),
		"stats":      stats,
		"recent":     recent,
	})
}

// partnerKeyTail 返回「是否已配置」与「密钥尾号」。尾号单独存一条记录：
// vault 里只存哈希、无法反推尾号，而面板需要显示尾号供运营辨认是哪把钥匙。
func (s *server) partnerKeyTail() (bool, string) {
	stored, err := s.vault.Get("partner-key")
	if err != nil {
		return false, ""
	}
	defer clear(stored)
	if strings.TrimSpace(string(stored)) == "" {
		return false, ""
	}
	tail, _ := s.vault.Get(partnerKeyTailRecord)
	defer clear(tail)
	return true, strings.TrimSpace(string(tail))
}

// savePartnerKeyTail 在写入密钥时一并留下尾号，供后台显示。
func (s *server) savePartnerKeyTail(key string) {
	_ = s.vault.Put(partnerKeyTailRecord, []byte(tail(key)))
}

// partnerRecords 开通记录。默认只看 succeeded；?status= 可看全部
// （processing/failed/review 对账用）。source 由 order_id 前缀区分：
// gift- 是后台手动赠送，其余是商城 API 订单。
func (s *server) partnerRecords(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	if status == "" {
		status = "succeeded"
	}
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 500 {
			limit = n
		}
	}
	records := []map[string]any{}
	total := 0
	if s.db != nil {
		rows, err := s.db.Query(`SELECT order_id,username,months,status,COALESCE(message,''),created,updated
			FROM partner_provisions WHERE status=? ORDER BY created DESC LIMIT ?`, status, limit)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var orderID, username, st, msg string
				var months int
				var created, updated int64
				if err := rows.Scan(&orderID, &username, &months, &st, &msg, &created, &updated); err != nil {
					continue
				}
				source := "shop-api"
				if strings.HasPrefix(orderID, "gift-") {
					source = "admin-gift"
				}
				records = append(records, map[string]any{
					"order_id": orderID, "username": username, "months": months,
					"status": st, "message": msg, "source": source,
					"created": created, "updated": updated,
				})
			}
		}
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM partner_provisions WHERE status=?`, status).Scan(&total); err != nil {
			total = len(records)
		}
	}
	reply(w, 200, map[string]any{"status": status, "total": total, "records": records})
}
