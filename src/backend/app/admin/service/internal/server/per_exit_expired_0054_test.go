// 原工作独占的直授自然到期，不改变同内容的离职安排。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPER0054GrantExpired 在原单批准后模拟授权跨日自然结束，替代不得重复清退。
func TestPER0054GrantExpired(t *testing.T) {
	a := setupTermCatalog(t, replacementCatalog0054)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	g := db.HcmDirectGrant.Query().Where(hcmdirectgrant.ItemID("per.roster")).OnlyX(ctx)
	a.exitLink(t, "DIRECT_GRANT", g.ID)
	c := approvedOriginal0054(t, a)
	// 模拟授权期限已过，原离职资料不发生任何变更。
	db.HcmDirectGrant.UpdateOne(g).SetValidUntil(time.Now().UTC().Add(-time.Second)).ExecX(ctx)
	verifyOriginal0054(t, prepareReplacement0054(t, c))
	sent := approvalConfirm(t, c.officer, entryAction(c.ready, "EXIT_REPLACE"))
	approvalConfirm(t, c.checker, approvalAction(sent, "APPROVE"))
	if db.HcmDirectGrant.GetX(ctx, g.ID).RevokedAt != nil {
		t.Fatal("自然到期被重复撤销")
	}
}
