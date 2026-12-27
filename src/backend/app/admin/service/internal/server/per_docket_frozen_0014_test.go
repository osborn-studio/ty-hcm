// 送审、撤回、退回全走实际 HTTP，核对原修订、当前办理、任务、来源、在办和参与链。
package server_test

import (
	"encoding/json"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	cl "go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	iv "go-wind-admin/app/admin/service/internal/data/ent/hcmperinvolvement"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/pkg/entgo/viewer"
)

// docketTerms14 真实审批、撤回与退回是不同的动作叶，分别授给原经办及独立核准人。
func docketTerms14(t *testing.T) (*termEnv, object, *ent.HcmPerDocket) {
	t.Helper()
	a := setupTermCatalog(t, func(items []object) []object {
		items = termItems(items)
		fields := object{"employmentNo": []string{"read"}, "effectiveOn": []string{"read"}, "term": []string{"read"}}
		for _, action := range []string{"withdraw", "return"} {
			items = append(items, object{"id": "per.term_" + action, "action": "term_" + action, "resource": "personnel", "name": "合成异动" + action,
				"objects": items[0]["objects"], "profile": approvalProfile(action, fields)})
		}
		return items
	})
	// 预览与决定均以各自当前身份登录。
	perDirect(t, a.fixture, a.userID, "term_withdraw")
	perDirect(t, a.fixture, a.account, "term_return")
	a.publishTerms(t)
	draft, d := termDocket0015(t, a)
	// 0016 接入后，异动只能由待提交阶段送审，入职另走核实阶段。
	if d.Stage != "SUBMIT" {
		d = a.db.Client.HcmPerDocket.UpdateOne(d).SetStage("SUBMIT").AddVersion(1).SaveX(viewer.NewSystemViewerContext(t.Context()))
	}
	return a, draft, d
}

// TestPER0014Frozen 新版资料使旧预览失效。同一送审命令重发仍只有一个在办和一个采用来源。
func TestPER0014Frozen(t *testing.T) {
	a, draft, d := docketTerms14(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	q := pendingAction(t, a.reader, approvalAction(draft, "SUBMIT"))
	if db.HcmPerClaim.Query().Where(cl.RevisionID(d.RevisionID)).ExistX(ctx) || db.HcmPerExclusion.Query().ExistX(ctx) {
		t.Fatal("预览提前占用了业务键")
	}
	(matrixRecord12{4001, "INDEPENDENT", per.InitialFieldMatrix()}).save(t, a.approvalEnv)
	a.reader.call(t, approvalPath+"change", q, 409)
	// 用新版重新预览，不复用旧命令。
	q = approvalAction(draft, "SUBMIT")
	out := approvalConfirm(t, a.reader, q)
	a.reader.call(t, approvalPath+"change", q, 200)
	checkFrozen14(t, db, d, out)
}

// checkFrozen14 冻结时保存当前登记、作用对象和公司与门店各自版本。
func checkFrozen14(t *testing.T, db *ent.Client, d *ent.HcmPerDocket, out object) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.GetX(ctx, d.RevisionID)
	// 只投影和核对本例关心的版本键。
	var frozen struct {
		Docket struct {
			ID, Root, OwnerEpoch, Version, Company, Store int64
			Basis                                         string
		}
	}
	ensure(t, json.Unmarshal(r.Snapshot, &frozen))
	x := frozen.Docket
	if r.AcceptNo == nil || out["acceptNo"] != *r.AcceptNo || r.SubmitterBindingID == nil || *r.SubmitterBindingID != d.OwnerBindingID ||
		x.ID != d.ID || x.Root != d.RootCaseID || x.OwnerEpoch != d.OwnerEpoch || x.Version != d.Version || x.Company != 1 || x.Store != 1 || x.Basis != d.BasisDigest {
		t.Fatal("未冻结真实申请依据及作用范围")
	}
	checkReservation14(t, db, d, r)
}

// checkReservation14 真实授权、来源和任务都指向同一个修订。
func checkReservation14(t *testing.T, db *ent.Client, d *ent.HcmPerDocket, r *ent.HcmRevision) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	c := db.HcmPerClaim.Query().Where(cl.RevisionID(r.ID)).OnlyX(ctx)
	h := db.HcmPerInvolvement.Query().Where(iv.RevisionID(r.ID), iv.RoleCode("HANDLER")).OnlyX(ctx)
	e := db.HcmPerExclusion.Query().OnlyX(ctx)
	task := db.HcmTask.Query().Where(hcmtask.RevisionID(r.ID)).OnlyX(ctx)
	if c.State != "OPEN" || e.RevisionID != r.ID || e.ClosedAt != nil || e.SubjectKey != d.SubjectKey || h.RoleBindingID != d.OwnerBindingID ||
		task.State != "OPEN" || !task.PoolMode {
		t.Fatal("来源、在办、参与和待办没有一起登记")
	}
}
