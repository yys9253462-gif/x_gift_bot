package site

import (
	"database/sql"
	"errors"
	"net/http"
	"regexp"
)

var adminCodeIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

// deleteCode permanently removes only codes that have never been redeemed or
// issued through the partner ledger. Used codes remain as an audit record.
func (s *server) deleteCode(w http.ResponseWriter, r *http.Request) {
	var q struct {
		ID string `json:"id"`
	}
	if !decode(w, r, &q) {
		return
	}
	if !adminCodeIDPattern.MatchString(q.ID) {
		message(w, http.StatusBadRequest, "兑换码无效。")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		message(w, http.StatusServiceUnavailable, "暂时无法删除兑换码。")
		return
	}
	defer tx.Rollback()
	var status, username string
	err = tx.QueryRow("SELECT status,username FROM codes WHERE id=?", q.ID).Scan(&status, &username)
	if errors.Is(err, sql.ErrNoRows) {
		message(w, http.StatusNotFound, "兑换码不存在，可能已被删除。")
		return
	}
	if err != nil {
		message(w, http.StatusServiceUnavailable, "无法读取兑换码状态。")
		return
	}
	if (status != "active" && status != "revoked") || username != "" {
		message(w, http.StatusConflict, "已兑换或正在处理的兑换码不能删除；请保留记录用于核对。")
		return
	}
	var issued int
	if err = tx.QueryRow("SELECT COUNT(*) FROM partner_orders WHERE code_id=?", q.ID).Scan(&issued); err != nil {
		message(w, http.StatusServiceUnavailable, "无法核对商城发码记录。")
		return
	}
	if issued != 0 {
		message(w, http.StatusConflict, "该兑换码已关联商城订单，不能删除以保留幂等与对账记录。")
		return
	}
	res, err := tx.Exec("DELETE FROM codes WHERE id=? AND status IN ('active','revoked') AND username=''", q.ID)
	if err != nil {
		message(w, http.StatusServiceUnavailable, "删除兑换码失败。")
		return
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		message(w, http.StatusConflict, "兑换码状态已变化，请刷新后重试。")
		return
	}
	if err = tx.Commit(); err != nil {
		message(w, http.StatusServiceUnavailable, "删除结果不确定，请刷新列表核实。")
		return
	}
	if _, err = s.vault.Delete("redemption:" + q.ID); err != nil {
		message(w, http.StatusServiceUnavailable, "兑换码已从列表删除，但保险库清理失败；请检查服务日志。")
		return
	}
	message(w, http.StatusOK, "未使用的兑换码已永久删除。")
}
