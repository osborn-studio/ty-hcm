// 切换服务后缺少密封设施须与缺少独立处置权区分。
package server_test

import (
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0018MissingVault 即使没有密封器也先核验操作者，已授权处理人的写入失败可按原号重试。
func TestPER0018MissingVault(t *testing.T) {
	a := takeoverFixture(t)
	// 查重预览具备完整依据，只有接手说明暂缺写入用途。
	rows := keyRows0034(t, "NAME", "ID", "DECISION_REASON")
	defer clear(rows)
	t.Setenv("PLAT_PER_KEYS_FILE", formalKeyFile0037(t, rows[:2]))
	cutover18(t, a.approvalEnv)
	a.officer = perLoginHTTP(t, a.fixture, a.officer.login)
	a.revokeEntry0016(t)
	a.checker.call(t, approvalPath+"preview", a.in, 403)
	q := pendingAction(t, a.officer, a.in)
	out := a.officer.call(t, approvalPath+"change", q, 503)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if out["reason"] != "PER_UNAVAILABLE" || db.HcmPerDocket.Query().OnlyX(ctx).Version != a.docket.Version ||
		db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_TAKEOVER")).ExistX(ctx) || db.HcmPerInvolvement.Query().ExistX(ctx) {
		t.Fatal("缺失密封器未正确报错或仍有接手写入")
	}
	// 恢复密封设施，使用相同原号和预览证明只接手一次。
	t.Setenv("PLAT_PER_KEYS_FILE", formalKeyFile0037(t, rows))
	restartSwitch18(t, a.approvalEnv)
	a.officer = perLoginHTTP(t, a.fixture, a.officer.login)
	a.officer.call(t, approvalPath+"change", q, 200)
	a.checkTakeover(t)
}
