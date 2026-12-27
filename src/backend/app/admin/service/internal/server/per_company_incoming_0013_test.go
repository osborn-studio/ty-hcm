// 公司版调整要重算调动双方的在办和真实办理人，不能把同店的另一雇主当成本公司。
package server_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmaccountepoch"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperclaim"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0013IncomingCompany 同一门店实际更换雇主，两家公司预览时分别只计一张单。
func TestPER0013IncomingCompany(t *testing.T) {
	a, _ := readyRoute15(t)
	a.companyRights15(t, true)
	seedMatrix12(t, a.approvalEnv, "co2")
	draft, d := a.companyMove15(t)
	a.targetStewards13(t)
	impactPool13(t, a.approvalEnv, companyScope13, 1)
	scope := object{"companyKey": "co2"}
	q := impactPool13(t, a.approvalEnv, scope, 1)
	// 仅登记版本变化，影响数不变也要拒绝旧凭证。
	ctx := viewer.NewSystemViewerContext(t.Context())
	a.db.Client.HcmPerDocket.UpdateOneID(d.ID).AddVersion(1).ExecX(ctx)
	t.Run("登记改版", func(t *testing.T) { a.reader.call(t, fieldsPath13+"save", q, 409) })
	approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	pending := impactPool13(t, a.approvalEnv, scope, 1)
	a.saveWithApprover13(t, pending)
}

// targetStewards13 负责人为经办人和另一名员工，当前审批人不在目标公司负责人之列。
func (a *transferEnv) targetStewards13(t *testing.T) {
	t.Helper()
	other := a.approvalAgent(t)
	stewardPool13(t, a.approvalEnv)
	ids := []uint32{member13(t, a.reader, false), member13(t, other, false)}
	q := object{"companyKey": "co2", "memberIds": ids, "reason": "接收公司指定", "requestKey": rand.Text(), "updateMask": "memberIds"}
	a.call(t, fieldsPath13+"stewards/set", q, 200)
}

// saveWithApprover13 在真实资料版落库前用第二个数据库连接核实审批账号已被预锁。
func (a *transferEnv) saveWithApprover13(t *testing.T, q object) {
	t.Helper()
	a.saveLock13(t, q, true)
}

// saveLock13 第二连接直接核实审批账号是否被预锁，不只凭保存结果推断。
func (a *transferEnv) saveLock13(t *testing.T, q object, want bool) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	id := int64(configActor11(t, a.checker).User.UserID)
	db.HcmAccountEpoch.GetX(ctx, id)
	var locked atomic.Bool
	db.HcmPerFieldPolicy.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(c context.Context, m ent.Mutation) (ent.Value, error) {
			// 本连接只跳过被其他事务锁住的行，不能以保存成功代替锁证据。
			rows, err := db.HcmAccountEpoch.Query().Where(hcmaccountepoch.ID(id)).ForUpdate(sql.WithLockAction(sql.SkipLocked)).All(ctx)
			if err != nil {
				return nil, err
			}
			locked.Store(len(rows) == 0)
			return next.Mutate(c, m)
		})
	})
	save13(t, a.reader, q)
	if locked.Load() != want {
		t.Errorf("审批账号锁定状态不符：got=%v want=%v", locked.Load(), want)
	}
}

// TestPER0013IncomingStores 原公司一店转入接收公司二店，接收公司在一店也有业务，但该单只影响二店。
func TestPER0013IncomingStores(t *testing.T) {
	a, _ := readyRoute15(t)
	a.companyRights15(t, true)
	seedMatrix12(t, a.approvalEnv, "co2")
	a.policy(t, "APPROVAL", "other-employer", object{"bookId": fmt.Sprint(a.book.ID), "company": "co2", "store": "4001"})
	(storeRoute15{"TRANSFER", false}).draftFor(t, a, a.destination("co2"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	d := docket0015(t, a.approvalEnv, "transfer", db.HcmPerPerson.Query().OnlyX(ctx).PersonKey)
	db.HcmPerDocket.UpdateOneID(d.ID).SetOtherOrgID(4002).AddVersion(1).ExecX(ctx)
	a.targetStewards13(t)
	// 原公司单据不能仅凭一店门店号进入接收公司的一店设置。
	scope := object{"companyKey": "co2", "orgId": 4001}
	old := a.reader.call(t, fieldsPath13+"read", scope, 200)
	q := object{"scope": scope, "companyVersion": old["companyVersion"], "mode": "INDEPENDENT", "data": old["data"], "updateMask": "data,mode"}
	if p := preview13(t, a.reader, q); p["inProgress"] != float64(0) {
		t.Error("调出门店冒充接收雇主的受影响门店")
	}
	impactPool13(t, a.approvalEnv, object{"companyKey": "co2", "orgId": 4002}, 1)
	impactPool13(t, a.approvalEnv, object{"companyKey": "co2"}, 1)
}

// TestPER0013ClosedSidesUnlocked 双侧调动办结后不再为资料设置预锁无关审批账号。
func TestPER0013ClosedSidesUnlocked(t *testing.T) {
	a, _ := readyRoute15(t)
	a.companyRights15(t, true)
	seedMatrix12(t, a.approvalEnv, "co2")
	draft, _ := a.companyMove15(t)
	sent := approvalConfirm(t, a.reader, approvalAction(draft, "SUBMIT"))
	approvalConfirm(t, a.checker, approvalAction(sent, "APPROVE"))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	revision := db.HcmPerDocket.Query().OnlyX(ctx).RevisionID
	// 先补齐办结执行，再验证资料设置不再预锁。
	completeIncoming13(t, a, revision)
	a.targetStewards13(t)
	scope := object{"companyKey": "co2"}
	old := a.reader.call(t, fieldsPath13+"read", scope, 200)
	q := object{"scope": scope, "companyVersion": old["companyVersion"], "mode": "INDEPENDENT", "data": old["data"], "updateMask": "data,mode"}
	matrixCells13(q, "storeView")["salary"] = "read"
	p := preview13(t, a.reader, q)
	if p["inProgress"] != float64(0) || p["eligible"] != float64(0) || p["blocked"] != float64(0) {
		t.Fatal("办结调动仍计为在办", p["inProgress"], p["eligible"], p["blocked"])
	}
	a.saveLock13(t, q, false)
}

// completeIncoming13 为尚未生效的调动补齐同修订的办结执行和实际影响。
func completeIncoming13(t *testing.T, a *transferEnv, revision int64) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	execution := db.HcmExecution.Query().Where(hcmexecution.RevisionID(revision)).OnlyX(ctx)
	if execution.State == "APPLIED" {
		return
	}
	// 只在尚未生效时补齐同修订的办结事实。
	tx, err := db.Tx(ctx)
	ensure(t, err)
	defer func() { _ = tx.Rollback() }()
	claim := tx.HcmPerClaim.Query().Where(hcmperclaim.RevisionID(revision)).OnlyX(ctx)
	result := "registered"
	if execution.ResultRef != nil {
		result = *execution.ResultRef
	}
	tx.HcmPerClaim.UpdateOne(claim).SetState("APPLIED").SetClosedAt(time.Now().UTC()).SetUpdatedAt(time.Now().UTC()).AddVersion(1).ExecX(ctx)
	tx.HcmPerEffect.Create().SetTenantID(claim.TenantID).SetBookID(claim.BookID).SetRevisionID(revision).SetSourceSystem(claim.SourceSystem).
		SetSourceKind(claim.SourceKind).SetSourceKey(claim.SourceKey).SetSourceVersion(claim.SourceVersion).SetDigest(claim.Digest).
		SetExecutionID(execution.ID).SetResultRef(result).SetAppliedAt(time.Now().UTC()).ExecX(ctx)
	tx.HcmExecution.UpdateOne(execution).SetState("APPLIED").SetFinishedAt(time.Now().UTC()).SetReceiptKey("applied").SetResultRef(result).ExecX(ctx)
	ensure(t, tx.Commit())
}
