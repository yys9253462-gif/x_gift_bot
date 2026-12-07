// Command unfreeze 解除处于 "creating" 状态且无付款证据订单的阻塞标记。
//
// 当前主干已移除旧版 CreationAttempts / CreationRetryable 永久冻结字段，
// 但历史记录或异常中断仍可能残留 LinkBlocked / ManualRecovery / RecoveryAttempts 等状态。
// 本工具严格校验不含任何付款证据后，才允许清除阻塞标记或重置恢复计数，防止重复扣款。
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"xgift/internal/checkout"
	"xgift/internal/vault"
	"xgift/internal/vaultpath"
)

const maxRecoveryBudget = 3

// hasPaymentEvidence 判断订单是否已包含任意付款证据；命中即严禁解冻，防止重复扣款。
func hasPaymentEvidence(r *checkout.Record) bool {
	if r == nil {
		return true
	}
	return r.SessionID != "" || r.URL != "" || r.PaymentMethod != "" ||
		r.ConfirmParameters != "" || r.ConfirmKey != "" ||
		r.SubmittedAt != 0 || r.PreflightSaved
}

// unfreezeRecord 校验并解除未付款 creating 订单的阻塞状态，返回是否有字段被修改。
func unfreezeRecord(r *checkout.Record, resetBudget bool) (bool, string, error) {
	if r == nil {
		return false, "", errors.New("拒绝: 订单记录为空")
	}
	if r.Status != "creating" {
		return false, "", errors.New("拒绝: 该订单不在 creating 状态")
	}
	if hasPaymentEvidence(r) {
		return false, "", errors.New("拒绝: 订单含付款证据，解冻可能导致重复扣款")
	}
	if r.RecoveryAttempts >= maxRecoveryBudget && !resetBudget {
		return false, "", errors.New("拒绝: 恢复重试预算已耗尽（如确认要重新尝试，加 --reset-budget）")
	}

	hasBlock := r.LinkBlocked || r.ManualRecovery || r.RecoveryAttempts > 0 || r.ReplacementCount > 0 || r.LastError != nil
	if !hasBlock && !resetBudget {
		return false, "该订单未被阻塞（当前主干已移除旧版创建冻结限制），无需处理", nil
	}

	changed := false
	if r.LinkBlocked {
		r.LinkBlocked = false
		changed = true
	}
	if r.ManualRecovery {
		r.ManualRecovery = false
		changed = true
	}
	if resetBudget {
		if r.RecoveryAttempts != 0 {
			r.RecoveryAttempts = 0
			changed = true
		}
		if r.ReplacementCount != 0 {
			r.ReplacementCount = 0
			changed = true
		}
		if r.LastError != nil {
			r.LastError = nil
			changed = true
		}
	}
	if !changed {
		return false, "订单阻塞状态未发生变化（如需清空恢复/替换计数，请加 --reset-budget）", nil
	}
	return true, "已清除阻塞状态，可以重新提交补单。", nil
}

func main() {
	resetBudget := false
	var recipient string
	for _, a := range os.Args[1:] {
		if a == "--reset-budget" {
			resetBudget = true
			continue
		}
		if recipient != "" {
			fmt.Fprintln(os.Stderr, "usage: unfreeze [--reset-budget] <recipient-id>")
			os.Exit(2)
		}
		recipient = a
	}
	if recipient == "" {
		fmt.Fprintln(os.Stderr, "usage: unfreeze [--reset-budget] <recipient-id>")
		os.Exit(2)
	}
	key := "checkout:" + recipient
	v, err := vault.Open(vaultpath.DB(), vaultpath.PasswordFile(), false)
	if err != nil {
		fmt.Fprintln(os.Stderr, "打开 vault 失败:", err)
		os.Exit(1)
	}
	defer v.Close()

	raw, err := v.Get(key)
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取订单失败:", err)
		os.Exit(1)
	}
	var r checkout.Record
	if json.Unmarshal(raw, &r) != nil {
		clear(raw)
		fmt.Fprintln(os.Stderr, "订单记录无法解析")
		os.Exit(1)
	}
	clear(raw)

	fmt.Printf("改前: status=%s recovery_attempts=%d replacements=%d link_blocked=%v manual_recovery=%v session=%q url=%q\n",
		r.Status, r.RecoveryAttempts, r.ReplacementCount, r.LinkBlocked, r.ManualRecovery, r.SessionID, r.URL)

	changed, msg, err := unfreezeRecord(&r, resetBudget)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if !changed {
		fmt.Fprintln(os.Stderr, msg)
		os.Exit(0)
	}

	b, err := json.Marshal(&r)
	if err != nil {
		fmt.Fprintln(os.Stderr, "序列化失败:", err)
		os.Exit(1)
	}
	defer clear(b)
	if err = v.Put(key, b); err != nil && !errors.Is(err, os.ErrDeadlineExceeded) {
		fmt.Fprintln(os.Stderr, "写回失败:", err)
		os.Exit(1)
	}
	fmt.Printf("改后: status=%s recovery_attempts=%d replacements=%d link_blocked=%v manual_recovery=%v\n",
		r.Status, r.RecoveryAttempts, r.ReplacementCount, r.LinkBlocked, r.ManualRecovery)
	fmt.Println(msg)
}
