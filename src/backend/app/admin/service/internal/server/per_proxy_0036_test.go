// 从已发原单到实际批准、查验及到岗，验证最新代录证据。
package server_test

import (
	"crypto/rand"
	"fmt"
	"strings"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"testing"

	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0036Evidence 没有本版代录记录时不能跳过核对。
func TestPER0036Evidence(t *testing.T) {
	a, draft, spec := entry0037(t, true)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	row := db.HcmPerDocket.Query().OnlyX(ctx)
	db.HcmPerDocket.UpdateOne(row).SetFillMode("PROXY").SetWriterRef(fmt.Sprint(row.OwnerBindingID)).AddVersion(1).ExecX(ctx)
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	r := db.HcmRevision.Query().OnlyX(ctx)
	a.proxy0036(t, issueInput(t, a, r).actor, "START")
	// 未确认可送审，现场见到本人仍不能替代确认事实。
	ap := a.approve0031(t, draft, spec)
	r = db.HcmRevision.GetX(ctx, r.ID)
	(&takeoverSample{approvalEnv: a, before: r}).confirmArrival(t)
	a.reader.call(t, approvalPath+"preview", entryAction(ap, "DISPATCH"), 409)
	self := self0035(t, a, db.HcmPerDocket.Query().OnlyX(ctx))
	a.proxy0036(t, self.Actor, "CONFIRM")
	approvalConfirm(t, a.reader, entryAction(ap, "DISPATCH"))
	if !db.HcmPerStaffOwner.Query().ExistX(ctx) {
		t.Fatal("本人确认后未按原批准办理")
	}
}

// proxy0036 以当前操作账号取得公共锁，从有效绑定追加证据，不从输入取经办人。
func (a *approvalEnv) proxy0036(t *testing.T, actor roles.Actor, kind string) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	row := a.db.Client.HcmPerDocket.Query().OnlyX(ctx)
	a.proxy0036Case(t, actor, kind, row)
}

// proxy0036Case 只在指定原单上追加代录事件，供多单正式流程使用。
func (a *approvalEnv) proxy0036Case(t *testing.T, actor roles.Actor, kind string, row *ent.HcmPerDocket) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	page := data.DocketPage{Case: row.CaseID, Revision: row.RevisionID, Version: row.Version, OwnerEpoch: row.OwnerEpoch, FillEpoch: row.FillEpoch}
	ensure(t, roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		d, err := page.Lock(ctx, tx, actor)
		if err != nil {
			return err
		}
		// 独立的账号和唯一请求号代表两次不同的真实办理。
		b := tx.HcmPersonBinding.Query().Where(hcmpersonbinding.UserID(int64(actor.UserID))).OnlyX(ctx)
		who := flow.Actor{MemberID: actor.MembershipID, BindingID: b.ID, PersonKey: b.PersonKey}
		key := rand.Text()
		k := tx.HcmCommand.Create().SetTenantID(1).SetBookID(d.BookID).SetActorKey(b.PersonKey).SetActionCode("PER_PROXY_" + kind).
			SetObjectKey(fmt.Sprintf("case:%d", d.CaseID)).SetRequestKey(key).SetRequestDigest(strings.Repeat("b", 64)).
			SetTraceID(key).SetOutcome("COMPLETED").SetResultRef(fmt.Sprint(d.RevisionID)).SaveX(ctx)
		event := perstore.ProxyEvent{Command: k, Actor: who, Action: per.ProxyAction{Kind: kind}, Reason: "NO_LOGIN"}
		return appendProxy0036(ctx, tx, event, d)
	}).Err)
}
