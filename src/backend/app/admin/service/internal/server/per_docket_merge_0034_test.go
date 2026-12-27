// 核准本人后，重复关联只回读，归根发生变化时必须核实原档案的直接映射。
package server_test

import (
	"errors"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0034MergedLink 发单前后分别合并一次，登记均保留最早的主体键。
func TestPER0034MergedLink(t *testing.T) {
	for _, when := range []string{"before", "after", "other"} {
		t.Run(when, func(t *testing.T) { mergedLink0034(t, when) })
	}
}

// mergedLink0034 发单时已有档案，稍后开户不应再消费一版在办。
func mergedLink0034(t *testing.T, when string) {
	t.Helper()
	a := rosterFixture(t)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	old := person0034(t, a, "original")
	root := a.matchPerson(t, a.book.ID, "P0058", "c")
	a.reader.call(t, draftPath+"create", draftCreate(), 200)
	f := issueInput(t, a, db.HcmRevision.Query().Where(r.ApprovalState("DRAFT")).OnlyX(ctx))
	f.subject = old.PersonKey
	merge := func() { mergePeople0034(t, db, old, root) }
	if when == "before" {
		merge()
	}
	ensure(t, f.personIssue0034(ctx, true))
	// 核实期间只能沿真实映射进入当前根，不能靠改写原单人员键转人。
	if when == "after" {
		merge()
	}
	if when == "other" {
		db.HcmPerDocket.UpdateOne(db.HcmPerDocket.Query().OnlyX(ctx)).SetPersonID(root.ID).AddVersion(1).ExecX(ctx)
	}
	checkLink0034(t, f, root, when)
}

// checkLink0034 版本只在确需切换时变化一次，排他不留旧键。
func checkLink0034(t *testing.T, f issueInput14, root *ent.HcmPerPerson, when string) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db
	reg := db.HcmPerRegistration.Query().OnlyX(ctx)
	link := perstore.DocketLink{Tenant: 1, Registration: reg.ID, Version: reg.Version, Revision: f.revision.ID}
	before := db.HcmPerDocket.Query().OnlyX(ctx)
	again := func() error { return f.link0034(t, link) }
	// 错误归属即使其他引用都一致也不能写入或提升原单版本。
	if when == "other" {
		if err := again(); !errors.Is(err, flow.ErrConflict) || db.HcmPerDocket.GetX(ctx, before.ID).Version != before.Version {
			t.Fatal("错配人员未拒绝", err)
		}
		return
	}
	ensure(t, again())
	first := db.HcmPerDocket.GetX(ctx, before.ID)
	ensure(t, again())
	verifyLink0034(t, f, first, root)
	if when == "before" && first.Version != before.Version || when == "after" && first.Version != before.Version+1 {
		t.Fatal("关联版本变化次数错误")
	}
}

// verifyLink0034 正式根、登记历史及本单在办保持一致。
func verifyLink0034(t *testing.T, f issueInput14, first *ent.HcmPerDocket, root *ent.HcmPerPerson) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db
	row := db.HcmPerDocket.GetX(ctx, first.ID)
	slot := db.HcmPerExclusion.Query().OnlyX(ctx)
	if row.Version != first.Version || row.PersonID == nil || *row.PersonID != root.ID || row.SubjectKey != root.PersonKey ||
		slot.SubjectKey != root.PersonKey || slot.Version != row.Version || db.HcmPerRegistration.Query().OnlyX(ctx).SubjectKey != f.subject {
		t.Fatal("归根后重复关联改写历史或未保留排他")
	}
}

// link0034 每次核实重新取账号及企业锁，不能复用前一事务。
func (f issueInput14) link0034(t *testing.T, link perstore.DocketLink) error {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), f.db
	return roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, f.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		return link.Associate(ctx, tx)
	}).Err

}

// mergePeople0034 发单前后分别更换归属，保留原档案键。
func mergePeople0034(t *testing.T, db *ent.Client, old, root *ent.HcmPerPerson) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db.HcmPerPerson.UpdateOne(old).SetState("MERGED").SetCanonicalID(root.ID).AddVersion(1).SetProofRef("confirmed-merge").ExecX(ctx)

}
