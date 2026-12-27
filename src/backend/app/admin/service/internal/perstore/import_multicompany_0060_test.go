// P44 两个真实账套、三家公司，甲丙两家公司共用一份待核修订。
package perstore

import (
	"context"
	core "entgo.io/ent"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/pkg/entgo/viewer"
	"os"
	"testing"
)

// thirdJob60 追加另一家公司同一人的实际工作，重新冻结全量原件与两方范围。
func thirdJob60() OpeningSubmission {
	x := originals60()
	v := x.Group.Rows[1]
	v.Number, v.Job.Job, v.Job.Quota = "B", "three", "ZC"
	v.Area = per.ActionArea{Book: 1, Company: "co3", Store: "4003"}
	v.Origin = perfile.ImportIdentity{Company: "co3", StaffNo: v.Number}.Origin(1)
	x.Group.Rows = append(x.Group.Rows, v)
	raw := perfile.Row{Tab: string(perfile.OpeningLayout), Line: 4, Values: map[string]string{"公司": "co3", "原工号": v.Number, "门店": "4003", "岗位": "合成"}}
	x.Originals[4] = OpeningOriginal{Row: raw, Store: 4003}
	// 与甲公司的接收店为同一门店，不得混用甲公司的授权。
	q := &x.Group.Review
	q.Maker.Areas = append(q.Maker.Areas, v.Area)
	q.Checker.Areas = append(q.Checker.Areas, v.Area)
	var rows []perfile.ImportOriginal
	for i, r := range x.Group.Rows {
		id := perfile.ImportIdentity{Subject: r.Person, Book: r.Area.Book, Company: r.Area.Company, StaffNo: r.Number}
		rows = append(rows, perfile.ImportOriginal{Digest: x.Originals[i+2].Row.Sum(), Identity: id})
	}
	complete60(&x, rows)
	x.Group.Frozen.Count, x.Group.Current.Count = 3, 3
	return x
}

// threeJobs60 仅在建样本初始数据时按实际行号写入冻结依据。
func threeJobs60(t *testing.T, x OpeningSubmission) *mirrorFixture14 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, os.Getenv("PLAT_TEST_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err = db.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	// 复用双镜像的真实组织、账套映射、命令及核对人。
	db.Client.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if m.Op() == core.OpCreate {
				thirdFields60(m, x)
			}
			return next.Mutate(ctx, m)
		})
	})
	return newMirrorFixture14DB(t, db.Client)
}

// thirdFields60 第三份工作复用首个修订，不复用其原工号或公司。
func thirdFields60(m ent.Mutation, x OpeningSubmission) {
	if v, ok := m.(*ent.HcmPerImportLineMutation); ok {
		if n, _ := v.RowNo(); n == 4 {
			v.SetStaffNo(x.Group.Rows[2].Number)
			return
		}
	}
	originalFields60(m, x)
}

// thirdSource60 在本组加第三条业务行，不增原单、命令或独立核对记录。
func thirdSource60(f *mirrorFixture14, x *OpeningSubmission) {
	first := f.lineOf(2)
	item := f.sourceItem(103, 3, f.group)
	f.db.HcmPerImportLine.Create().SetTenantID(1).SetAttemptKey("attempt").SetSubjectKey(first.SubjectKey).SetCompanyKey("co3").
		SetBatchID(first.BatchID).SetGroupID(f.group).SetItemID(item.ID).SetRowNo(4).SetBookID(first.BookID).SetSourceBookID(item.BookID).
		SetCommandID(*first.CommandID).SetCaseID(*first.CaseID).SetRevisionID(*first.RevisionID).SetReviewID(*first.ReviewID).SetState("PENDING").SaveX(f.ctx)
	// 原件和镜像关联逐条建立，第三条共享第一份命令。
	x.Attempt.Ref.Group = f.group
	x.Receipt.Ref = x.Attempt.Ref
	x.Group.Frozen.Group, x.Group.Current.Group = f.group, f.group
	x.Receipt.State, x.Receipt.Case, x.Receipt.Revision = "ACCEPTED", *first.CaseID, *first.RevisionID
	for i, m := range f.rows {
		x.Checks[m.Revision.Book] = OpeningCheckRef{Version: 3, Command: m.Checker.Command}
		item60(f, x, i, x.Originals[i+2].Row)
	}
	extra := x.Receipt.Lines[0]
	extra.Item, extra.Route.Row, extra.Route.Origin = item.ID, 4, x.Group.Rows[2].Origin
	x.Attempt.Unit.Lines = append(x.Attempt.Unit.Lines, extra.Route)
	x.Attempt.Items[4] = item.ID
	x.Receipt.Lines = append(x.Receipt.Lines, extra)
}

// TestPER0060OneReview 两方权限各缺一行都回滚，齐备后同账套两家公司共一份核对。
func TestPER0060OneReview(t *testing.T) {
	if os.Getenv("PLAT_TEST_DSN") == "" {
		t.Skip("需隔离库")
	}
	x := thirdJob60()
	f := threeJobs60(t, x)
	thirdSource60(f, &x)
	if _, err := x.Group.Plan(); err != nil {
		t.Fatal("名单不合格", err)
	}
	checkRights60(t, f, x)
	approveThree60(t, f, x)
}

// checkRights60 同店也要分别核对两家公司的权限。
func checkRights60(t *testing.T, f *mirrorFixture14, x OpeningSubmission) {
	t.Helper()
	for _, a := range []*per.ActionAuthority{&x.Group.Review.Maker, &x.Group.Review.Checker} {
		all := a.Areas
		a.Areas = all[:len(all)-1]
		if proof, err := decide60(f, x); err == nil || proof != "" {
			t.Fatal("缺丙公司权限仍批准")
		}
		f.checkRolledBack()
		a.Areas = all
	}
}

// approveThree60 整组受理只能产生两个镜像、三条通过的明细。
func approveThree60(t *testing.T, f *mirrorFixture14, x OpeningSubmission) {
	t.Helper()
	proof, err := decide60(f, x)
	if err != nil || len(proof) != 64 {
		t.Fatal("同账套多公司未能整组核对", err)
	}
	if f.db.HcmPerReview.Query().CountX(f.ctx) != 2 {
		t.Fatal("按公司重复核对")
	}
	// 对每条明细核对批准状态，防止只批准主单。
	rows := f.db.HcmPerImportLine.Query().AllX(f.ctx)
	if len(rows) != 3 {
		t.Fatal("核对漏行")
	}
	for _, line := range rows {
		if line.State != "APPROVED" {
			t.Fatal("明细未核准")
		}
	}
}
