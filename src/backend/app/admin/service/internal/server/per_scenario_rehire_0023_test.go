// P78 旧员工仅恢复本人会话，历史审批角色不能随登录恢复。
package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/accountwrite"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	b "go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	m "go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
	"time"
)

// TestPER0023RehireLogin 原可用的平台审批会话在停用和复登后均不能取得普通权限。
func TestPER0023RehireLogin(t *testing.T) {
	a := rosterFixture(t)
	q := registration23(t, a)
	a.checker.call(t, "routes", nil, 200)
	o := stopAccount23(t, a)
	a.checker.call(t, "routes", nil, 401)
	v := &q.Issue.Registration
	v.Owner, v.Login, v.Name, v.Subject, v.AfterVerified = o, "", "", "m2", unfiled23
	var plan service.IssuedTerms
	plan.Offer.Company, plan.Offer.Store, plan.Offer.Start, plan.Offer.Amount = "co1", 4001, q.Issue.Start, "10111.11"
	q.Seal = plan.Seal(offerStore23(t), q.Issue)
	// 重入仍使用原登录名和凭据，首次会话和复登会话必须各自核权。
	id, err := configActor11(t, a.reader).RegisterEntry(t.Context(), q)
	require.NoError(t, err)
	a.checker.call(t, "routes", nil, 401)
	current := perLoginHTTP(t, a.fixture, a.checker.login)
	current.call(t, "routes", nil, 401)
	status := current.call(t, "enterprise-personnel-entry/status", object{"caseId": fmt.Sprint(id)}, 200)
	require.Equal(t, "WRITABLE", status["accessState"])
	require.Equal(t, int64(o.User), a.db.Client.HcmPerEntryAccess.Query().OnlyX(viewer.NewSystemViewerContext(t.Context())).UserID)
}

// stopAccount23 以平台实际停用和该代离职来源作为返聘前置状态。
func stopAccount23(t *testing.T, a *approvalEnv) *data.EntryOwner {
	t.Helper()
	c, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	u := uint32(a.account.(float64))
	member := c.Membership.Query().Where(m.UserID(u), m.IsPrimary(true)).OnlyIDX(ctx)
	binding := c.HcmPersonBinding.Query().Where(b.UserID(int64(u)), b.PersonKey("m2")).OnlyIDX(ctx)
	v := c.HcmAccountEpoch.GetX(ctx, int64(u))
	now := time.Now().UTC()
	tx, err := c.Tx(ctx)
	require.NoError(t, err)
	// 离职事务另由 0050 负责，此处只置入既有离职来源。
	_, err = accountwrite.Apply(ctx, tx, accountwrite.Input{Action: "DISABLE", UserID: u, TenantID: 1, MembershipID: member, ExpectedVersion: v.Version, At: now})
	require.NoError(t, err)
	epoch := tx.HcmAccountEpoch.GetX(ctx, int64(u)).Version
	raw, err := json.Marshal([]data.EntryStop{{Kind: "EXIT", Source: binding, Epoch: epoch, From: now}})
	require.NoError(t, err)
	tx.HcmAccountEpoch.UpdateOneID(int64(u)).SetStopSources(raw).ExecX(ctx)
	require.NoError(t, tx.Commit())
	return &data.EntryOwner{User: u, Member: member, Binding: binding, Epoch: epoch}
}

// unfiled23 不允许用未建档场景绕过已有正式档案的关联。
func unfiled23(ctx context.Context, tx *ent.Tx, v data.VerifiedEntry) error {
	r, err := tx.HcmPerRegistration.Get(ctx, v.ID)
	if err != nil || r.Version != v.Version || r.SubjectKey != "m2" {
		return roles.ErrConflict
	}
	any, err := tx.HcmPerPerson.Query().Exist(ctx)
	if err != nil || any {
		return roles.ErrConflict
	}
	return nil
}
