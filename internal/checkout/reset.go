package checkout

// 失败订单一键重置。
//
// 背景（2026-10-12）：「立即赠送」失败一次后，接收方的 checkout 记录会
// 卡在 creating（attempts 用尽）或其它不可自动恢复的状态，用户再次点击
// 发起赠送只会得到 "creation retry budget is unavailable or exhausted"。
// 以前运营只能改数据库手动删记录，所以面板上必须有一个等价的安全入口。
//
// 安全规则（与 tools/voidorder 逐条对齐，宁可少清不可错清）：
//   - 只清该接收方名下、不含任何付款证据的记录（未 session、未提交、
//     未 saved preflight、未 succeeded）；
//   - 有付款证据（含 requires_action 的 3DS 挂起单）一律保留并回报原因，
//     避免清了之后重新发起造成重复扣款；
//   - 只按 username 匹配，不动其它账号的记录。
import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"xgift/internal/vault"
)

// ResetFailedGift clears the stuck payment-free checkout records of one
// recipient and reports what was kept and why. It returns the number of
// cleared records.
func ResetFailedGift(v *vault.Vault, username string) (cleared int, kept []string, err error) {
	user := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(username), "@"))
	if user == "" {
		return 0, nil, errors.New("username is required")
	}
	if !regexp.MustCompile(`^[a-z0-9_]{1,15}$`).MatchString(user) {
		return 0, nil, errors.New("invalid username")
	}
	names, err := v.Names("checkout:")
	if err != nil {
		return 0, nil, err
	}
	for _, name := range names {
		raw, gerr := v.Get(name)
		if gerr != nil {
			continue // 读不到的记录不猜内容，留给实体工具排查
		}
		var r Record
		if json.Unmarshal(raw, &r) != nil {
			clear(raw)
			continue
		}
		if !strings.EqualFold(r.Username, user) {
			clear(raw)
			continue
		}
		if r.Status == "succeeded" || !unsubmitted(&r) {
			clear(raw)
			kept = append(kept, keepReason(name, &r))
			continue
		}
		clear(raw)
		// Delete 只删密文行，不需要密钥语义；失败继续上报，不静默。
		if _, derr := v.Delete(name); derr != nil {
			return cleared, kept, derr
		}
		cleared++
	}
	return cleared, kept, nil
}

func keepReason(name string, r *Record) string {
	switch {
	case r.Status == "succeeded":
		return name + "：订单已成功，不可重置"
	case r.Status == "requires_action":
		return name + "：订单等待银行 3DS 验证，需先完成或等其过期作废，不可重置"
	case r.PaymentMethod != "" || r.SessionID != "" || r.SubmittedAt != 0 || r.PreflightSaved:
		return name + "：订单含付款证据，可能已扣款，不可重置"
	default:
		return name + "：订单状态 " + r.Status + " 不支持自动重置"
	}
}
