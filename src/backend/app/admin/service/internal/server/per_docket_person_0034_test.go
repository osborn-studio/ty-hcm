// 发单引用已核本人，临时号不推测档案，已有档案的跨店在办同时进入接手范围。
package server_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// personIssue0034 独立的核实凭据在同一事务保存，发单不得接收外部传入的人员主键。
func (f issueInput14) personIssue0034(ctx context.Context, verified bool) error {
	return roles.AttemptTransaction(ctx, f.db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, f.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		q := f.record14(ctx, tx)
		// 只有核实成功才留凭据，并把新版本作为发单前件。
		if verified {
			reg, err := tx.HcmPerRegistration.UpdateOneID(q.RegistrationID).SetVerifiedRef("confirmed-person").AddVersion(1).Save(ctx)
			if err != nil {
				return err
			}
			q.RegistrationVersion = reg.Version
		}
		_, err := q.Open(ctx, tx)
		return err
	}).Err
}

// person0034 当前核准档案不依赖正在发单的草稿。
func person0034(t *testing.T, a *approvalEnv, key string) *ent.HcmPerPerson {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	var rev *ent.HcmRevision
	if db.HcmFlowRule.Query().ExistX(ctx) {
		// 真实审批预览会校验全部配置，沿用本例经真实服务发布的规则。
		tx, err := db.Tx(ctx)
		ensure(t, err)
		defer cleanup.Finish(tx.Rollback)
		row := tx.HcmCase.Create().SetTenantID(1).SetBookID(a.book.ID).SetBusinessCode("PER").SetObjectKey("prior").SetCompanyKey("co1").SaveX(ctx)
		rev = approvedRow(t, tx, row, tx.HcmFlowRule.Query().OnlyX(ctx))
		ensure(t, tx.Commit())
	} else {
		rev = a.approvalRevision(t, a.book.ID, "previous-person")
	}
	return a.db.Client.HcmPerPerson.Create().SetTenantID(1).SetOriginBookID(a.book.ID).SetRevisionID(rev.ID).SetPersonKey(key).
		SetPersonNo("P0034").SetDisplayName("另一合成人员").SetState("ACTIVE").SetProofRef("prior").SaveX(viewer.NewSystemViewerContext(t.Context()))
}

// TestPER0034IssuePerson 相同的人员键须有正式核实依据，核准的原号本人只允许一笔在办入职。
func TestPER0034IssuePerson(t *testing.T) {
	a := rosterFixture(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	db.OrgUnit.Create().SetID(4001).SetTenantID(1).SetCode("S1").SetName("一店").SetType("DIVISION").ExecX(ctx)
	db.OrgUnit.Create().SetID(4002).SetTenantID(1).SetCode("S2").SetName("二店").SetType("DIVISION").ExecX(ctx)
	installPool0015(t, a.fixture)
	p := person0034(t, a, "known-person")
	// 同一人两笔入职不得因为新建了另一份草稿而绕过限制。
	for range 2 {
		a.reader.call(t, draftPath+"create", draftCreate(), 200)
	}
	rows := db.HcmRevision.Query().Where(r.ApprovalState("DRAFT")).Order(ent.Asc(r.FieldID)).AllX(ctx)
	f := issueInput(t, a, rows[0])
	f.subject = p.PersonKey
	ensure(t, f.personIssue0034(ctx, true))
	row := db.HcmPerDocket.Query().OnlyX(ctx)
	if row.PersonID == nil || *row.PersonID != p.ID {
		t.Fatal("已核本人发单未写人员根")
	}
	// 昨日另一店的不同事项也必须出现在接手核权全集中。
	otherStore0034(t, f, rows[1], p.ID)
}

// otherStore0034 另一家门店同人的在办异动只有正式员工引用相同。
func otherStore0034(t *testing.T, f issueInput14, rev *ent.HcmRevision, id int64) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	f.db.HcmPerDocket.Create().SetTenantID(1).SetBookID(rev.BookID).SetCaseID(rev.CaseID).SetRootCaseID(rev.CaseID).SetRevisionID(rev.ID).
		SetKind("MOVE").SetSubjectKey("earlier-registration").SetPersonID(id).SetCompanyKey("co1").SetOrgID(4002).SetOwnerMember(rev.OwnerMemberID).
		SetOwnerBindingID(rev.OwnerBindingID).SetStage("SUBMIT").SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).
		SetBasisDigest(strings.Repeat("a", 64)).SetForm([]byte("{}")).ExecX(ctx)
	// 按正式人员归属重建完整门店清单，与临时登记键无关。
	scope := perstore.CandidateScope{Tenant: 1, Day: time.Now(), People: []int64{id}}
	attempt := roles.AttemptTransaction(ctx, f.db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, f.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		scope.InProgress = directory.CandidateDockets(ctx, tx, scope.Tenant)
		return scope.Load(ctx, tx)
	})
	ensure(t, attempt.Err)
	if !slices.Equal(scope.Stores, []int64{4001, 4002}) {
		t.Fatal("接手漏店", scope.Stores)
	}
}

// TestPER0034PendingPerson 仅提交登记号且恰好同键，不能自动关联本人。
func TestPER0034PendingPerson(t *testing.T) {
	a := rosterFixture(t)
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	p := person0034(t, a, "unconfirmed")
	a.reader.call(t, draftPath+"create", draftCreate(), 200)
	f := issueInput(t, a, db.HcmRevision.Query().Where(r.ApprovalState("DRAFT")).OnlyX(ctx))
	a.reader.call(t, draftPath+"create", draftCreate(), 200)
	// 故意让登记键与正式档案相同，验证仍然需要本人核实依据。
	f.subject = p.PersonKey
	ensure(t, f.personIssue0034(ctx, false))
	if db.HcmPerDocket.Query().Where(d.PersonIDNotNil()).ExistX(ctx) {
		t.Fatal("未经核准抢先归根")
	}
	f.revision = db.HcmRevision.Query().Where(r.ApprovalState("DRAFT"), r.IDNEQ(f.revision.ID)).OnlyX(ctx)
	if err := f.personIssue0034(ctx, true); !errors.Is(err, flow.ErrConflict) {
		t.Fatal("重复发起", err)
	}
}
