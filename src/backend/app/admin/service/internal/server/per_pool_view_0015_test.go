// 真实入职原件资格、资料换版、缺员受阻、终止和预留退还。
package server_test

import (
	"crypto/rand"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmfileref"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/pkg/entgo/viewer"
)

// originalCatalog0015 审批同一来源必须同时覆盖工作台和所有必看资料，含原件用途。
func originalCatalog0015(items []object) []object {
	items = rosterItems(items)
	for _, it := range items {
		if it["action"] == "approve" {
			p := it["profile"].(object)
			p["states"] = []string{"PENDING", "APPROVING"}
			p["fields"] = object{"staffNo": []string{"read"}, "arrivalDate": []string{"read"}, "name": []string{"read"},
				"identity.number": []string{"read"}, "salary": []string{"read"}, "identity.photo": []string{"original"}}
		}
	}
	return items
}

// asset0015 为已上传的合成材料登记双面同件，全程只用随机标识及合成数据。
func asset0015(t *testing.T, a *approvalEnv, d *ent.HcmPerDocket) *ent.HcmPerAsset {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	ref := db.HcmFileRef.Query().Where(hcmfileref.RevisionID(d.RevisionID), hcmfileref.RemovedAtIsNil()).OnlyX(ctx)
	secret := db.HcmPerSecret.Create().SetTenantID(d.TenantID).SetCaseID(d.CaseID).SetUID(rand.Text()).
		SetItem("identity.photo").SetObjectKey(rand.Text()).SetKeyVersion(1).SetDigest(ref.ContentDigest).SaveX(ctx)
	return db.HcmPerAsset.Create().SetTenantID(d.TenantID).SetFileRefID(ref.ID).SetSecretID(secret.ID).
		SetCategory("ID_BOTH").SetEdition(1).SetSeq(1).SetFirstAt(time.Now()).SetSizeBytes(1).SetFieldSet([]byte(`["identity.photo"]`)).SaveX(ctx)
}

// submitEntry0015 缺少材料与具备原件查看资格是两个独立前提。
func submitEntry0015(t *testing.T, a *approvalEnv) (object, *ent.HcmPerDocket) {
	t.Helper()
	onboardFixture(t, a)
	draft := a.completeEntry(t, true)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	d := docket0015(t, a, "entry", "registration")
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	asset0015(t, a, d)
	return approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT")), d
}

// TestPER0015OriginalBlocked 原有成员仍具审批资格但资料权限全部失效，先重查再受阻。
func TestPER0015OriginalBlocked(t *testing.T) {
	a := approvalAt(t, originalCatalog0015, "4001")
	agent := a.approvalAgent(t, "recover", "exception_return")
	out, d := submitEntry0015(t, a)
	a.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 400)
	// 任何核看前都不能批准，单纯查看待办不生成凭据。
	m := matrixRecord12{4001, "INDEPENDENT", per.InitialFieldMatrix()}
	m.fields["approvalView"]["identity.photo"] = "none"
	m.save(t, a)
	a.checker.call(t, approvalPath+"preview", approvalAction(out, "APPROVE"), 403)
	blocked := approvalConfirm(t, agent, approvalAction(out, "SUSPEND"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).OnlyX(ctx).State != "BLOCKED" || db.HcmPerSeat.Query().OnlyX(ctx).State != "HELD" {
		t.Fatal("受阻前未核实无人或提前释放了预留")
	}
	q := approvalAction(blocked, "EXCEPTION_RETURN")
	q["reason"] = "重查仍无人可以核看，退回本次申请"
	approvalConfirm(t, agent, q)
	a.released(t, "RETURNED")
}

// viewLog0015 在隔离库按材料读取约定生成单件单阶段证据，不制作或读取任何真实密文。
func viewLog0015(t *testing.T, a *approvalEnv, read perstore.ApprovalRead, phase string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	proof, err := perstore.LoadApprovalOriginals(ctx, db, perstore.ApprovalRange{Tenant: 1, Book: a.book.ID, Revisions: []int64{read.Docket.RevisionID}})
	ensure(t, err)
	material := proof[read.Docket.RevisionID]
	scope, set := read.Digests(material)
	piece := material.Pieces[0]
	// 三个阶段必须来自同一账号、一次完整读取和同一任务行。
	db.HcmPerViewLog.Create().SetTenantID(1).SetBookID(a.book.ID).SetUserID(read.UserID).SetBindingID(read.Pool.BindingID).
		SetPurpose("APPROVAL").SetFieldCode("identity.photo").SetTraceKey(rand.Text()).SetScopeDigest(scope).SetSetDigest(set).
		SetTaskID(read.Task.ID).SetGeneration(read.Task.Generation).SetPoolID(read.Pool.ID).SetRevisionID(read.Docket.RevisionID).
		SetCaseID(read.Docket.CaseID).SetAssetID(piece.AssetID).SetSecretID(piece.SecretID).SetReadKey(read.ReadKey).SetPhase(phase).ExecX(ctx)
}

// TestPER0015OriginalProof 缺少完整返回、展示确认或跨读取拼接均不能通过。
func TestPER0015OriginalProof(t *testing.T) {
	a := approvalAt(t, originalCatalog0015, "4001")
	out, d := submitEntry0015(t, a)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	read := perstore.ApprovalRead{Docket: d, Task: db.HcmTask.Query().OnlyX(ctx), Pool: db.HcmPerTaskPool.Query().OnlyX(ctx),
		UserID: int64(db.User.Query().Where(user.Username("independent_checker")).OnlyIDX(ctx)), Company: 1, ReadKey: rand.Text()}
	q := approvalAction(out, "APPROVE")
	viewLog0015(t, a, read, "AUTHORIZED")
	a.checker.call(t, approvalPath+"preview", q, 400)
	viewLog0015(t, a, read, "DELIVERED")
	other := read
	other.ReadKey = rand.Text()
	viewLog0015(t, a, other, "CONFIRMED")
	a.checker.call(t, approvalPath+"preview", q, 400)
	viewLog0015(t, a, read, "CONFIRMED")
	approvalConfirm(t, a.checker, q)
	if db.HcmExecution.Query().CountX(ctx) != 1 || db.HcmPerViewLog.Query().CountX(ctx) != 4 {
		t.Fatal("没有按本人本次完整核看批准")
	}
}
