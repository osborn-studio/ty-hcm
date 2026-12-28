// 凭据由真实登录和选账在同一企业锁内重验，不能凭旧的身份参数放行。
package server_test

import (
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
	"testing"
)

// proofQuery36 与正式入口一样从当前登录和选账重建仓储。
func proofQuery36(t *testing.T, o *originals21, d *ent.HcmPerDocket, key string) data.EntryViewProofQuery {
	t.Helper()
	a, err := o.auth.Resolve(t.Context(), o.reader.token)
	ensure(t, err)
	actor := roles.Actor{TenantID: a.TenantID, UserID: a.UserID, MembershipID: a.MembershipID, Admin: a.Admin, Epoch: a.Epoch,
		BookID: a.BookID, Choice: a.Choice, SelectionEnabled: a.SelectionEnabled, RequireShared: true}
	w := directory.Workflow{User: a, Editor: directory.UserEditor{Actor: actor, Token: o.reader.token, Access: roles.New(o.db.Client)}, Endpoint: "PER"}
	access := directory.EntryOriginalAccess{OriginalAccess: directory.OriginalAccess{Workflow: w, Store: o.store}}
	route := per.ViewRoute{Tenant: d.TenantID, Book: d.BookID, User: int64(a.UserID), Binding: d.OwnerBindingID, Case: d.CaseID, Revision: d.RevisionID, OwnerEpoch: d.OwnerEpoch, Purpose: "VERIFY"}
	return data.EntryViewProofQuery{Repo: access.Repo(), Request: per.ViewRequest{Route: route, Asset: o.file.ID, Edition: o.file.Edition}, Key: key}
}

// TestPER0036ViewProofChanges 先通过 HTTP 展示，再分别改变有效日、单据版、代次、绑定或核验权限。
func TestPER0036ViewProofChanges(t *testing.T) {
	for _, change := range []string{"date", "version", "epoch", "binding", "revoke"} {
		t.Run(change, func(t *testing.T) {
			o := prepareItem36(t)
			key := viewKey36(t, o)
			q := proofQuery36(t, o, o.d, key)
			changeProof36(t, o, change)
			ctx := viewer.NewSystemViewerContext(t.Context())
			tx, err := o.db.Client.Tx(ctx)
			ensure(t, err)
			defer func() { ensure(t, tx.Rollback()) }()
			// 锁内不得再以旧查询参数复用已经失效的展示。
			_, err = roles.LockPersonnel(ctx, tx, q.Repo.Store.Session, roles.AccountOperation{})
			ensure(t, err)
			if id, err := data.ReadEntryViewProof(ctx, tx, q); err == nil || id != 0 {
				t.Fatal("旧凭据通过", change)
			}
		})
	}
}

// changeProof36 独立改变一项条件以免被其他版本门槛遮住。
func changeProof36(t *testing.T, o *originals21, change string) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	update := o.db.Client.HcmPerDocket.UpdateOneID(o.d.ID)
	switch change {
	case "date":
		update.SetEffectiveOn(o.d.EffectiveOn.AddDate(0, 0, 1)).ExecX(ctx)
	case "version":
		update.AddVersion(1).ExecX(ctx)
	case "epoch":
		update.AddOwnerEpoch(1).ExecX(ctx)
	// 单独变更有效绑定，账号和自然人保持一致。
	case "binding":
		rebindExportReader(t, o.approvalEnv)
	case "revoke":
		revokeEntry(t, o.fixture, o.readerID(t), o.verifyGrant)
	}
}
