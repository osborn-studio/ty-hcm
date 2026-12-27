// 独立 PostgreSQL 随机模式上验证真实原单、企业锁、待办池和命令事件。
package server_test

import (
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtask"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// installPool0015 仅对 OpenTest 创建的本次随机模式安装项目现成的任务池与登记约束。
func installPool0015(t *testing.T, f *fixture) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	schema, err := f.db.Client.HcmBook.Query().Aggregate(func(*entsql.Selector) string { return "current_schema()" }).String(ctx)
	ensure(t, err)
	u, err := url.Parse(os.Getenv("PLAT_TEST_DSN"))
	ensure(t, err)
	// 绝不对共享模式或开发库执行安装。
	if u.Hostname() != "127.0.0.1" || u.Path != "/plat_test" || !strings.HasPrefix(schema, "plat_") {
		t.Fatal("不是隔离测试模式")
	}
	args := u.Query()
	args.Set("search_path", schema)
	u.RawQuery = args.Encode()
	db, err := sql.Open("postgres", u.String())
	ensure(t, err)
	t.Cleanup(func() { ensure(t, db.Close()) })
	preparePool0015(t, db, f)
}

// preparePool0015 检查真实账套的创建时间，不拼接或改写安装语句。
func preparePool0015(t *testing.T, db *sql.DB, f *fixture) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	book := f.db.Client.HcmBook.Query().OnlyX(ctx)
	var created time.Time
	ensure(t, db.QueryRowContext(ctx, "SELECT created_at FROM hcm_book WHERE id=$1", book.ID).Scan(&created))
	if !created.Equal(book.CreatedAt) {
		t.Fatal("与合成账套不是同一个模式")
	}
	// 只执行现有任务池约束。
	ddl, err := os.ReadFile("../data/migrations/per_docket_references.sql")
	ensure(t, err)
	_, err = db.ExecContext(ctx, string(ddl))
	ensure(t, err)
}

// docket0015 只补上 0014 提供的修订登记，草稿、授权与办理均从真实服务取得。
func docket0015(t *testing.T, a *approvalEnv, form, subject string) *ent.HcmPerDocket {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	r := db.HcmRevision.Query().Where(hcmrevision.FormKey(form), hcmrevision.ApprovalState("DRAFT")).OnlyX(ctx)
	stage := docketStage15(form)
	f := issueInput(t, a, r)
	f.subject = subject
	var d *ent.HcmPerDocket
	// 登记与企业在办同成败。
	attempt := roles.AttemptTransaction(ctx, db, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, f.actor, roles.AccountOperation{}); err != nil {
			return err
		}
		var err error
		d, err = f.handling0015(t, tx, stage)
		return err
	})
	ensure(t, attempt.Err)
	installPool0015(t, a.fixture)
	return d
}

// handling0015 真实店号、原经办、当版绑定与根单一并登记，入职同时建立在办。
func (f issueInput14) handling0015(t *testing.T, tx *ent.Tx, stage string) (*ent.HcmPerDocket, error) {
	t.Helper()
	ctx, r := viewer.NewSystemViewerContext(t.Context()), f.revision
	b := tx.HcmPerDocket.Create().SetTenantID(r.TenantID).SetBookID(r.BookID).SetCaseID(r.CaseID).SetRootCaseID(r.CaseID).
		SetRevisionID(r.ID).SetKind(strings.ToUpper(r.FormKey)).SetSubjectKey(f.subject).SetCompanyKey("co1").SetOrgID(4001).
		SetOwnerMember(r.OwnerMemberID).SetOwnerBindingID(r.OwnerBindingID).SetStage(stage).SetFillMode("NONE").SetFillEpoch(1).
		SetAllowedFields([]byte("[]")).SetBasisDigest(strings.Repeat("a", 64)).SetForm([]byte("{}"))
	if r.FormKey == "entry" {
		b.SetFillMode("SELF").SetWriterRef(f.subject)
	}
	d, err := b.Save(ctx)
	if err == nil && r.FormKey == "entry" {
		err = perstore.ReserveDocket(ctx, tx, d)
	}
	return d, err
}

// termDocket0015 昨日合成入职仍属旧流程，今日异动有独立登记。
func termDocket0015(t *testing.T, a *termEnv) (object, *ent.HcmPerDocket) {
	t.Helper()
	a.allowPeriod(t, "", "")
	draft := a.reader.call(t, termPath+"create", a.termSource(t, "STATUS", "REGULAR", 0), 200)
	person := a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	return draft, docket0015(t, a.approvalEnv, "term", person.PersonKey)
}

// TestPER0015Task 即使首代只有一人，也要先建立开放式候选池，不能指定实办人。
func TestPER0015Task(t *testing.T) {
	a := termsSetup(t)
	a.publishTerms(t)
	draft, d := termDocket0015(t, a)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	q := approvalAction(draft, "SUBMIT")
	out := approvalConfirm(t, a.reader, q)
	task := db.HcmTask.Query().Where(hcmtask.RevisionID(d.RevisionID)).OnlyX(ctx)
	if !task.PoolMode || task.State != "OPEN" || task.AssigneeBindingID != nil || task.PrincipalMemberID != nil || task.AssigneeMemberID != nil {
		t.Fatal("新任务未以空指派组池")
	}
	// 重试后只保留一份开放来源，原任务保持旧版指派。
	a.reader.call(t, approvalPath+"change", q, 200)
	row := db.HcmPerTaskPool.Query().OnlyX(ctx)
	if row.TaskID == nil || *row.TaskID != task.ID || row.ActorKey != "m2" || row.ClosedAt != nil || row.SourceKey == "" || row.Generation != 1 || out["state"] != "PENDING" {
		t.Fatal("没有按该修订和首代登记审批授权")
	}
	if db.HcmTask.Query().Where(hcmtask.PoolMode(false)).CountX(ctx) != 1 {
		t.Fatal("旧任务被改写")
	}
}

// TestPER0015EntryRequiresOriginal 仅有旧审批许可不具有入职原件资格，不得受理。
func TestPER0015EntryRequiresOriginal(t *testing.T) {
	a := approvalAt(t, rosterItems, "4001")
	onboardFixture(t, a)
	draft := a.completeEntry(t, true)
	a.call(t, approvalPath+"publish", approvalRule(t, a.matchEnv, object{"mode": "PERSON", "personKey": "m2"}), 200)
	docket0015(t, a, "entry", "registration")
	a.reader.call(t, approvalPath+"preview", approvalAction(draft, "SUBMIT"), 409)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	if db.HcmTask.Query().CountX(ctx) != 0 || db.HcmPerClaim.Query().CountX(ctx) != 0 || db.HcmPerSeat.Query().CountX(ctx) != 0 {
		t.Fatal("缺少原件资格时生成了待办、来源或预留")
	}
}

// docketStage15 入职从核验步骤登记，其他表单从待提交步骤登记。
func docketStage15(form string) string {
	if form == "entry" {
		return "VERIFY"
	}
	return "SUBMIT"
}
