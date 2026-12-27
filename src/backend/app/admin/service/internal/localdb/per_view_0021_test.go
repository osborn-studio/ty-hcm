// 仅在正式保护已启用的合成目录中，实测查看记录与任务、池行和原件的关联。
package localdb

import (
	"bytes"
	"context"
	"testing"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/service"
)

// viewSources 原单的经办人为 31，另造不相关的 32 为核看人，绝不借用经办人的绑定。
const viewSources = `INSERT INTO sys_users(id,tenant_id,username) VALUES(32,1,'reader');
 INSERT INTO sys_memberships(id,tenant_id,user_id) VALUES(32,1,32);
 INSERT INTO hcm_account_epoch(user_id) VALUES(32);
 INSERT INTO hcm_person_binding(id,user_id,person_key,evidence_ref,bound_at)
 VALUES(32,32,'synthetic-reader','test','2026-01-01T00:00:00Z');
 INSERT INTO hcm_task(id,tenant_id,book_id,revision_id,step_no,node_code,state,resolution,pool_mode)
 VALUES(44,1,1,6,1,'hr','OPEN','{}',true);
 INSERT INTO hcm_per_task_pool(id,tenant_id,book_id,task_id,generation,member_id,binding_id,actor_key,source_key,basis_digest)
 VALUES(45,1,1,44,1,32,32,'reader','self',repeat('a',64))`

// TestPER0021Guarded 即使授权替身放行，也只有属于当前审批的池行才可签发三段凭据。
func TestPER0021Guarded(t *testing.T) {
	f := guardedMaterial(t)
	p, raw := materialPlan(t)
	p.Category = "ID_BOTH"
	asset := f.attach(t, p, raw)
	if _, err := f.db.db.ExecContext(f.ctx, viewSources); err != nil {
		t.Fatal("建立合成任务失败", err)
	}
	r := f.viewRepo(asset)
	q := per.ViewRequest{Asset: asset.ID, Edition: asset.Edition, Route: per.ViewRoute{
		Tenant: 1, Book: 1, User: 32, Binding: 32, Case: 4, Revision: 6, OwnerEpoch: 1, Task: 44, Step: 1, Generation: 1, Pool: 45, Purpose: "APPROVAL"}}
	// 真实传送方将范围、角色及池行校验留给第 2 批。
	f.checkView(t, r, q, raw)
}

// viewRepo 只有身份、范围和修订集合使用合成依据，传输和持久化均用实际实现。
func (f *materialFixture) viewRepo(a data.UploadedAsset) data.ViewRepo {
	r := data.ViewRepo{Store: f.store}
	// 与原单经办人分开提供真实的查看账号。
	r.Store.Session.UserID, r.Store.Session.MembershipID = 32, 32
	r.Revision = func(context.Context, *ent.Tx, per.ViewRequest) (per.OriginalSet, error) {
		file := per.Original{ID: a.ID, Edition: a.Edition, Category: a.Category, Secret: a.Ref.ID, UID: a.Ref.UID, Scope: "case-a"}
		return per.OriginalSet{Document: "ID", Confirmed: true, Files: []per.Original{file}}, nil
	}
	r.Authorize = func(_ context.Context, _ *ent.Tx, route per.ViewRoute, _ per.OriginalSet) (per.ViewGrant, error) {
		return per.ViewGrant{Route: route, Member: 32, Qualification: 1, Source: "self", Allowed: true, Scope: materialDigest([]byte("synthetic"))}, nil
	}
	r.Pool = func(context.Context, *ent.Tx, per.ViewGrant) error { return nil }
	return r
}

// checkView 错误池行必须回滚。正确请求在完整展示后才可计为核看。
func (f *materialFixture) checkView(t *testing.T, r data.ViewRepo, q per.ViewRequest, raw []byte) {
	svc := service.ViewService{Store: r}
	var body bytes.Buffer
	send := func(_ context.Context, b []byte) (int, error) { return body.Write(b) }
	wrong := q
	wrong.Route.Pool++
	if key, err := svc.Download(f.ctx, wrong, send); err == nil || key != "" || body.Len() != 0 {
		t.Fatal("错误池行取得原件")
	}
	// 仅有授准和完整返回，决定仍要拒绝。
	key, err := svc.Download(f.ctx, q, send)
	if err != nil || key == "" || !bytes.Equal(body.Bytes(), raw) {
		t.Fatal("合成原件传输失败", err)
	}
	f.checkDisplay(t, r, per.ViewTicket{Request: q, ReadKey: key})
}

// checkDisplay 在真实的外层事务中复核同一组证明，不代替实际同意。
func (f *materialFixture) checkDisplay(t *testing.T, r data.ViewRepo, key per.ViewTicket) {
	f.checkEvidence(t, r, key.Request.Route, false)
	if (service.ViewService{Store: r}).Displayed(f.ctx, key) != nil {
		t.Fatal("展示登记失败")
	}
	f.checkEvidence(t, r, key.Request.Route, true)
	if f.db.Client.HcmPerViewLog.Query().CountX(f.ctx) != 3 {
		t.Fatal("三阶段记录缺失或错误授准未回滚")
	}
}

// checkEvidence 只允许提交具备完整证据的事务。
func (f *materialFixture) checkEvidence(t *testing.T, r data.ViewRepo, route per.ViewRoute, complete bool) {
	tx, err := f.db.Client.Tx(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	// 同意前的锁内检查不得另开一笔事务。
	ok := r.RequireViewed(f.ctx, tx, route) == nil
	if ok {
		err = tx.Commit()
	} else {
		err = tx.Rollback()
	}
	if err != nil || ok != complete {
		t.Fatal("核看证据不符")
	}
}
