// 0060 用真实的跨账套合成原批验证名单组核准前的事务回查。
package directory

import (
	"context"
	"errors"
	"os"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// selected60 从真实预检的默认选择取跨公司人组。
func selected60(t *testing.T, f *importFixture) (perstore.ImportAttempt, map[int]per.ActionArea) {
	t.Helper()
	p := f.plan(t)
	groups, e := p.Select(p.Basis.First, ImportSelection{Snapshot: p.Snapshot}, allowImports)
	if e != nil {
		t.Fatal(e)
	}
	// 每个原件行按实际业务账套确定独立核对范围。
	areas := map[int]per.ActionArea{}
	for n, v := range f.index.Facts {
		areas[n] = per.ActionArea{Book: v.Book, Company: v.Company, Store: "乙店"}
	}
	for _, entry := range groups {
		if len(entry.Unit.Lines) == 2 {
			u := entry.Unit
			r := perstore.ImportRef{Tenant: 1, Book: u.Book, Batch: 6, Group: 7, Attempt: "合成名单", Key: u.Key, Digest: u.Digest}
			return perstore.ImportAttempt{Ref: r, Unit: u, Items: map[int]int64{2: 2, 3: 3}}, areas
		}
	}
	t.Fatal("缺跨公司组")
	return perstore.ImportAttempt{}, nil
}

// data60 单独随机模式，只建立平台锁和原文件。
func data60(t *testing.T) (context.Context, *ent.Client) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	d, e := localdb.OpenTest(ctx, os.Getenv("PLAT_TEST_DSN"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(d.Close)
	if e = d.Client.Schema.Create(ctx); e != nil {
		t.Fatal(e)
	}
	// 仅准备办理锁需要的企业、合成账号和控制行。
	db := d.Client
	db.Tenant.Create().SetID(1).SetName("合成企业").SetCode("syn60").SetStatus("ON").ExecX(ctx)
	db.User.Create().SetID(1).SetTenantID(1).SetUsername("synthetic60").SetStatus("NORMAL").ExecX(ctx)
	db.HcmTenantGuard.Create().SetID(1).ExecX(ctx)
	db.HcmAccountEpoch.Create().SetID(1).ExecX(ctx)
	return ctx, db
}

// basis60 仅使用核实后的引用，授权各自覆盖全部公司。
func basis60(a perstore.ImportAttempt, areas map[int]per.ActionArea) perstore.OpeningGroup {
	all := []per.ActionArea{areas[2], areas[3]}
	r := perstore.OpeningReview{Tenant: 1, Person: "甲", Members: []string{"甲"}, Salary: true}
	r.Maker = per.ActionAuthority{Tenant: 1, Root: "经办", Action: "enroll_submit", Basis: "来源甲", Areas: all, Salary: true}
	r.Checker = per.ActionAuthority{Tenant: 1, Root: "核对", Action: "enroll_check", Basis: "来源乙", Areas: all, Salary: true}
	b := perstore.OpeningBasis{Group: 7, Attempt: a.Ref.Attempt, Digest: a.Ref.Digest, Facts: a.Ref.Key, Maker: r.Maker.Basis, Checker: r.Checker.Basis, Count: 2}
	g := perstore.OpeningGroup{Frozen: b, Current: b, Review: r, Names: perstore.OpeningNames{Epoch: 1, Set: "候选"}, Complete: true, Day: "2028-01-01"}
	for _, v := range a.Unit.Lines {
		row := perstore.OpeningRow{Origin: v.Origin, Person: "甲", Area: areas[v.Row], Number: "0008", Pay: "待遇", HiredOn: "2026-01-02", Enabled: g.Day}
		row.Profile = perstore.OpeningProfile{Name: "姓名", Phone: "手机", Document: "证件", Card: "共用卡"}
		row.Job = per.SeatNeed{Job: row.Area.Company, Quota: "编制", Labor: true, FTE: "1", Exempt: true, Reason: "批准"}
		g.Rows = append(g.Rows, row)
	}
	return g
}

// source60 保持原件摘要与各行真实业务范围配对。
type source60 struct {
	perstore.OpeningRow        // 公司原号及已核身份
	sum                 string // 本次原件行摘要
}

// mirror60 每个账套各有原命令和待核修订，原组只挂本账套修订。
func mirror60(ctx context.Context, db *ent.Client, a perstore.ImportAttempt, row source60) perstore.ImportLink {
	b, k := row.Area.Book, a.Ref
	n := int(6 - b)
	route := perstore.ImportRoute{Row: n, Book: b, Origin: row.Origin}
	db.HcmCommand.Create().SetID(b).SetTenantID(1).SetBookID(b).SetActorKey("经办").SetActionCode("PER_ENROLL").SetObjectKey(k.Key).
		SetRequestKey(k.Attempt).SetRequestDigest(k.Digest).SetTraceID("合成").SetOutcome("COMPLETED").SetResultRef("核对").ExecX(ctx)
	db.HcmRevision.Create().SetID(b).SetTenantID(1).SetBookID(b).SetCaseID(b).SetRevisionNo(1).SetOwnerMemberID(1).
		SetOwnerBindingID(2).SetFormKey("enroll").SetFormVersion("1").SetPayload([]byte("{}")).SetApprovalState("DRAFT").ExecX(ctx)
	db.HcmPerReview.Create().SetID(b).SetTenantID(1).SetBookID(b).SetCommandID(b).SetRevisionID(b).SetMemberID(1).SetBindingID(2).
		SetActorKey("经办").SetKind("OPENING").SetObjectKey(k.Key).SetGeneration(1).SetBasisDigest(k.Key).SetState("PENDING").ExecX(ctx)
	savedLine60(ctx, db, k, row)
	m := perstore.ImportMirror{Command: b, CommandBook: b, CommandCase: b, Revision: b, RevisionBook: b, RevisionCase: b, Attempt: k.Attempt, Use: "REVIEW"}
	return perstore.ImportLink{Ref: k, Item: a.Items[n], Route: route, Mirror: m}
}

// savedLine60 原件在受理账套，核对及原号在实际业务账套。
func savedLine60(ctx context.Context, db *ent.Client, k perstore.ImportRef, row source60) {
	b := row.Area.Book
	n := 6 - b
	db.HcmPerItem.Create().SetID(n).SetTenantID(1).SetBookID(k.Book).SetGroupID(7).SetSourceSystem("PER").SetSourceKind("OPENING").
		SetSourceKey(row.Origin).SetSourceVersion("1").SetSheetKey("OPENING").SetRowNo(int32(n)).SetDigest(row.sum).SetIssues([]byte("[]")).SetDataRef("合成").ExecX(ctx)
	db.HcmPerImportLine.Create().SetTenantID(1).SetAttemptKey(k.Attempt).SetSubjectKey("甲").SetCompanyKey(row.Area.Company).
		SetStaffNo(row.Number).SetBatchID(6).SetGroupID(7).SetItemID(n).SetRowNo(int32(n)).SetBookID(b).SetSourceBookID(k.Book).
		SetCommandID(b).SetCaseID(b).SetRevisionID(b).SetReviewID(b).SetState("REVIEW").ExecX(ctx)
}

// ready60 原回执允许与原件行序不同。
func ready60(t *testing.T, ctx context.Context, db *ent.Client) OpeningEvidence {
	f := newImportFixture(t)
	a, areas := selected60(t, f)
	rows, err := f.first.Layout.Check(f.raw)
	if err != nil {
		t.Fatal(err)
	}
	g := basis60(a, areas)
	k := a.Ref
	db.HcmPerGroup.Create().SetID(7).SetTenantID(1).SetBookID(k.Book).SetBatchID(6).SetGroupKey(k.Key).SetDigest(k.Digest).
		SetState("ACCEPTED").SetCaseID(k.Book).SetRevisionID(k.Book).ExecX(ctx)
	r := perstore.ImportReceipt{Ref: k, State: "ACCEPTED", Case: k.Book, Revision: k.Book}
	// 每个镜像持有原工作簿上对应行的摘要，即使重启后回执顺序相反。
	r.Lines = []perstore.ImportLink{mirror60(ctx, db, a, source60{g.Rows[1], rows[1].Sum()}), mirror60(ctx, db, a, source60{g.Rows[0], rows[0].Sum()})}
	return OpeningEvidence{Attempt: a, Receipt: r, Group: g, Verdict: "PASS"}
}

// selectedBook60 当前有效选择。
type selectedBook60 int64

// Current 核对夹具中的原账套仍处于选中状态。
func (b selectedBook60) Current(id int64) bool { return int64(b) == id }

// Revision 本场景只发生一次选账，不模拟切账。
func (b selectedBook60) Revision() uint64 { return 1 }

// checked60 所有核实依据只在平台锁内提供。
func checked60(db *ent.Client, q *OpeningEvidence) OpeningCheck {
	b := q.Attempt.Ref.Book
	a := roles.Actor{TenantID: 1, UserID: 1, MembershipID: 1, BookID: b, SelectionEnabled: true, Choice: selectedBook60(b)}
	return OpeningCheck{Store: roles.New(db), Actor: a, Related: func(context.Context, *ent.Tx) ([]uint32, error) { return []uint32{1}, nil },
		Read: func(_ context.Context, tx *ent.Tx, s roles.AccountSnapshot) (OpeningEvidence, error) {
			if tx == nil || s.Now.IsZero() {
				return OpeningEvidence{}, roles.ErrForbidden
			}
			return *q, nil
		}}
}

// TestPER0060Linked 核准前重验授予范围及冻结版，不能把旧核对直接套入新组。
func TestPER0060Linked(t *testing.T) {
	ctx, db := data60(t)
	q := ready60(t, ctx, db)
	check := checked60(db, &q)
	d, e := check.Inspect(ctx)
	if e != nil || d.Action != "APPLY" || len(d.Plan.Create) != 2 {
		t.Fatal("整组回查", d.Action, e)
	}
	// 模拟核对前资料换版，原批不得沿用旧依据。
	q.Group.Current.Facts = "重核后依赖"
	d, e = check.Inspect(ctx)
	if e != nil || d.Action != "RETURN" || len(d.Plan.Create) != 0 {
		t.Fatal("依据变更", d.Action, e)
	}
	q.Group.Current = q.Group.Frozen
	q.Group.Review.Checker.Salary = false
	d, e = check.Inspect(ctx)
	if e != nil || d.Action != "REASSIGN" {
		t.Fatal("核对失权", d.Action, e)
	}
}

// TestPER0060Crossed 其他账套的镜像凭据有误时不能只放行本账套。
func TestPER0060Crossed(t *testing.T) {
	ctx, db := data60(t)
	q := ready60(t, ctx, db)
	c := checked60(db, &q)
	q.Group.Rows[0].Number = "8"
	denied60(t, c)
	// 还原带前零的原号后，单独验证镜像不能指向另一账套。
	q.Group.Rows[0].Number = "0008"
	q.Receipt.Lines[0].Mirror.RevisionBook = 17
	denied60(t, c)
	q.Receipt.Lines[0].Mirror.RevisionBook = q.Receipt.Lines[0].Route.Book
	db.HcmPerReview.UpdateOneID(4).SetBasisDigest("其他核对").ExecX(ctx)
	denied60(t, c)
	c.Read = nil
	if _, e := c.Inspect(ctx); !errors.Is(e, roles.ErrForbidden) {
		t.Fatal("缺原组读权限", e)
	}
}

// denied60 不得泄露计划或猜测退组。
func denied60(t *testing.T, c OpeningCheck) {
	t.Helper()
	if d, e := c.Inspect(t.Context()); !errors.Is(e, roles.ErrConflict) || d.Action != "" || len(d.Plan.Create) != 0 {
		t.Fatal("跨组凭证未拒绝", d.Action, e)
	}
}

// TestPER0060Lookup 未知只查，不能因为当前核对可过或有别的组回执就采用。
func TestPER0060Lookup(t *testing.T) {
	ctx, db := data60(t)
	q := ready60(t, ctx, db)
	c := checked60(db, &q)
	q.Receipt = perstore.ImportReceipt{Ref: q.Attempt.Ref, State: "UNKNOWN"}
	d, e := c.Inspect(ctx)
	if e != nil || d.Action != "QUERY" || len(d.Plan.Create) != 0 {
		t.Fatal("未明被采用", d.Action, e)
	}
	q.Receipt.Ref.Attempt = "其他尝试"
	denied60(t, c)
}
