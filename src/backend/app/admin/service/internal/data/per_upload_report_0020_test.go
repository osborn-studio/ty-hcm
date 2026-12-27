// 预检全批失败也要有可回读、可按首传期限清理的问题清单。
package data

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/perfile"
)

// reportBook20 用受理过的上传命令和两个登记号模拟预检，均未发起单人业务。
type reportBook20 struct {
	ctx  context.Context // 隔离库事务身份。
	repo UploadRepo      // 已授权的上传者。
	plan UploadPlan      // 锁内核实的意图。
	now  *time.Time      // 首传与重试时钟。
	end  time.Time       // 原上传截止。
	use  SecretUse       // 待登记问题清单的来源。
}

// rejectedBook20 第一行缺姓名，第二行编号误用科学计数法。
func rejectedBook20(t *testing.T) *reportBook20 {
	t.Helper()
	r, ctx, now := fixture20(t)
	raw, err := perfile.Workbook([]perfile.Sheet{{Name: "人员", Rows: [][]string{
		{"来源键", "来源版本", "人员号", "姓名"}, {"reg-a", "v1", "0007", ""}, {"reg-b", "v1", "3e7", "合成人乙"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	p := plan20(raw)
	p.Category, p.Extension, p.Binding = "IMPORT", "xlsx", 9
	// 本批无员工、无原单。原命令和上传均按真实主键登记。
	p.Command = reportCommand20(ctx, r.Store.DB, p, "first")
	first := begin20(t, ctx, r, p)
	if _, err = r.Receive(ctx, part20(p, 1, raw)); err != nil {
		t.Fatal(err)
	}
	u := SecretUse{Tenant: p.Tenant, Book: p.Book, Command: p.Command, Company: "synthetic"}
	return &reportBook20{ctx: ctx, repo: r, plan: p, now: now, end: first.Deadline, use: u}
}

// reportCommand20 生成真实导入命令，另一条只用来核对串批拒绝。
func reportCommand20(ctx context.Context, db *ent.Client, p UploadPlan, key string) int64 {
	return db.HcmCommand.Create().SetTenantID(p.Tenant).SetBookID(p.Book).SetActorKey(p.Actor).SetActionCode("PER_IMPORT").
		SetObjectKey(p.Target).SetRequestKey(key).SetRequestDigest(p.Digest).SetTraceID(key).SetOutcome("ACCEPTED").SetResultRef("IMPORT").SaveX(ctx).ID
}

// problems20 从本次验签的物理行预检，不能用假原单或首个已受理人员充当依据。
func problems20(t *testing.T, b *ImportSource) []perfile.Row {
	t.Helper()
	body, err := perfile.Workbook([]perfile.Sheet{b.Sheet})
	if err != nil {
		t.Fatal(err)
	}
	defer clear(body)
	checks := perfile.Options{Mode: "CREATE", Tab: "人员", Format: "xlsx"}
	rows, err := checks.Check(body)
	if err != nil || len(rows) != 2 || len(rows[0].Issues) != 1 || len(rows[1].Issues) != 1 {
		t.Fatal("应有两个未受理的业务错误", err)
	}
	return rows
}

// report 在预检原事务中保留报告引用，正式副本仍须有真实归属。
func (f *reportBook20) report(t *testing.T) (SecretRef, error) {
	t.Helper()
	var out SecretRef
	err := f.repo.Workbook(f.ctx, f.plan, func(c context.Context, _ *ent.Tx, b *ImportSource) error {
		a := adopt20()
		a.Use.Command, a.Use.Case, a.Use.Person = f.plan.Command, 0, 0
		if _, err := b.Adopt(c, []int{2}, a); err == nil {
			t.Fatal("未归单资料成为个人副本")
		}
		// 问题报告只用上传的授权依据，旧调用即使传了首行资料也不能串件。
		var err error
		out, err = b.Report(c, f.use, problems20(t, b))
		return err
	})
	return out, err
}

// TestPER0020RejectedReport 预检前没有正式批次或员工，首传后第二十三小时仍能生成唯一问题清单。
func TestPER0020RejectedReport(t *testing.T) {
	f := rejectedBook20(t)
	*f.now = f.end.Add(-time.Hour)
	first, err := f.report(t)
	if err != nil {
		t.Fatal("全批未受理不能回读问题清单", err)
	}
	again, err := f.report(t)
	if err != nil || first != again {
		t.Fatal("重传换了报告", err)
	}
	f.check(t, first, 0)
	// 同一上传的第二个登记入口也只能复用原件。
	f.repeat(t, first)
	*f.now = f.end
	if _, err = f.report(t); err == nil || f.repo.Store.DB.HcmPerSecret.Query().CountX(f.ctx) != 1 {
		t.Fatal("到期仍可重取或生成新报告")
	}
}

// check 一份报告只属于原上传人和本次命令，不带单人字段。
func (f *reportBook20) check(t *testing.T, ref SecretRef, batch int64) {
	t.Helper()
	db := f.repo.Store.DB
	row := db.HcmPerSecret.Query().OnlyX(f.ctx)
	if row.Item != "REPORT" || reference(row) != ref || row.CommandID == nil || *row.CommandID != f.plan.Command || row.CaseID != nil || row.PersonID != nil ||
		(row.BatchID == nil) != (batch == 0) || batch != 0 && *row.BatchID != batch || db.HcmPerAsset.Query().ExistX(f.ctx) {
		t.Fatal("报告关联了错误的批次、人员或原单")
	}
	f.checkUse(t, row.ID)
	body, err := f.repo.Store.Keys.verify(row)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(body)
	checkReport20(t, body)
}

// checkUse 与新版模板共用登记键、上传人、授权公司和首传截止。
func (f *reportBook20) checkUse(t *testing.T, id int64) {
	t.Helper()
	use := f.repo.Store.DB.HcmPerRetention.Query().OnlyX(f.ctx)
	want := fmt.Sprintf("import/%d/report", f.plan.Command)
	if use.SecretID != id || use.BookID != f.plan.Book || use.CaseID != nil || use.SubjectKey == nil || *use.SubjectKey != f.plan.Actor ||
		use.CompanyKey == nil || *use.CompanyKey != f.use.Company || use.ScopeKey != want || use.DueAt == nil || !use.DueAt.Equal(f.end) {
		t.Fatal("问题清单错挂或另起期限")
	}
}

// checkReport20 回读位置和改法，不输出源行或业务值。
func checkReport20(t *testing.T, body []byte) {
	t.Helper()
	sheets, err := perfile.ReadWorkbook(body)
	if err != nil || len(sheets) != 1 || sheets[0].Name != "错误清单" || len(sheets[0].Rows) != 3 {
		t.Fatal("问题清单不可回读", err)
	}
	for i, want := range []string{"人员/2/4/REQUIRED/补齐必填列和对应值", "人员/3/3/TEXT_ID/使用文本编号，保留前导零，禁止科学计数法"} {
		line := sheets[0].Rows[i+1]
		if len(line) != 6 || strings.Join(line[:5], "/") != want || line[5] != fmt.Sprint("R", i+1) {
			t.Fatal("定位、改法错误或清单带入原值")
		}
	}
}

// repeat 模拟 SaveIssues 走同一登记键，重放必须复用，变更报告不得覆盖。
func (f *reportBook20) repeat(t *testing.T, first SecretRef) {
	t.Helper()
	err := f.repo.Workbook(f.ctx, f.plan, func(c context.Context, tx *ent.Tx, b *ImportSource) error {
		u := f.use
		u.Subject, u.Scope, u.Due = f.plan.Actor, fmt.Sprintf("import/%d/report", b.Ticket.ID), &b.Ticket.Deadline
		rows := problems20(t, b)
		body := reportBody20(t, rows)
		defer clear(body)
		// 在已有事务中直接使用第 9 批的写入参数。
		ref, err := f.repo.Store.Write(c, tx, SecretWrite{Use: u, Item: "REPORT", Plain: body})
		if err != nil || ref != first {
			t.Fatal("另一路重复登记", err)
		}
		rows[0].Issues[0].Column++
		if _, err = b.Report(c, u, rows); err == nil {
			t.Fatal("同次上传覆盖原问题清单")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// reportBody20 独立生成同一份受控清单，不复用第一次写入的缓冲区。
func reportBody20(t *testing.T, rows []perfile.Row) []byte {
	t.Helper()
	body, err := perfile.Report(rows)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

// bindBatch 为当前上传挂入真实的受理批次。错误场景故意关联另一次命令。
func (f *reportBook20) bindBatch(command int64) int64 {
	p, db := f.plan, f.repo.Store.DB
	batch := db.HcmPerBatch.Create().SetTenantID(p.Tenant).SetBookID(p.Book).SetCommandID(command).SetKind("IMPORT").
		SetOwnerID(int64(f.repo.Store.Session.UserID)).SetBindingID(p.Binding).SetSnapshotVersion(1).SetScopeDigest(p.Digest).
		SetDigest(p.Digest).SetCriteria([]byte(`{"version":1}`)).SetState("RECEIVED").SetExpiresAt(f.end).SaveX(f.ctx)
	db.HcmPerUpload.UpdateOneID(p.Command).SetBatchID(batch.ID).ExecX(f.ctx)
	return batch.ID
}

// TestPER0020ReportBatch 只有原上传所在企业、账套和受理命令对应的批次才可关联。
func TestPER0020ReportBatch(t *testing.T) {
	f := rejectedBook20(t)
	db := f.repo.Store.DB
	f.bindBatch(reportCommand20(f.ctx, db, f.plan, "other"))
	if _, err := f.report(t); err == nil || db.HcmPerSecret.Query().ExistX(f.ctx) {
		t.Fatal("接受另一上传的批次")
	}
	db.HcmPerBatch.Query().OnlyX(f.ctx).Update().SetState("FAILED").SetFinishedAt(time.Now()).AddVersion(1).ExecX(f.ctx)
	batch := f.bindBatch(f.plan.Command)
	ref, err := f.report(t)
	if err != nil {
		t.Fatal("真实批次无法出报告", err)
	}
	f.check(t, ref, batch)
}

// TestPER0020ReportAttach 首次预检后才建立批次，复查只补挂原报告。
func TestPER0020ReportAttach(t *testing.T) {
	f := rejectedBook20(t)
	original, err := f.report(t)
	if err != nil {
		t.Fatal(err)
	}
	db := f.repo.Store.DB
	old := db.HcmPerSecret.Query().OnlyX(f.ctx)
	batch := f.bindBatch(f.plan.Command)
	now, err := f.report(t)
	original.Version++
	if err != nil || now != original || db.HcmPerSecret.Query().OnlyX(f.ctx).Digest != old.Digest {
		t.Fatal("后建批次重复密封或更换了清单", err)
	}
	f.check(t, now, batch)
	// 原用途封闭后重试不能另建或复活原清单。
	db.HcmPerRetention.Query().OnlyX(f.ctx).Update().SetState("CLOSED").SetClosedAt(time.Now()).AddVersion(1).ExecX(f.ctx)
	if _, err = f.report(t); err == nil || db.HcmPerRetention.Query().CountX(f.ctx) != 1 || db.HcmPerSecret.Query().CountX(f.ctx) != 1 {
		t.Fatal("预检重试恢复了封闭报告")
	}
}

// TestPER0020ReportSource 报告不能跨企业、账套或命令。提前截止的授权不能因首传时钟延长。
func TestPER0020ReportSource(t *testing.T) {
	f := rejectedBook20(t)
	original := f.use
	for _, field := range []*int64{&f.use.Tenant, &f.use.Book, &f.use.Command} {
		*field++
		if _, err := f.report(t); err == nil || f.repo.Store.DB.HcmPerSecret.Query().ExistX(f.ctx) {
			t.Fatal("串用上传来源仍登记了报告")
		}
		f.use = original
	}
	// 即使旧调用传了首行人员和原单，也不能因此把临时清单归到该人。
	f.end = f.end.Add(-time.Hour)
	f.use.Due = &f.end
	f.use.Case, f.use.Person, f.use.Subject, f.use.Scope = 4, 17, "other", "case/4/report"
	ref, err := f.report(t)
	if err != nil {
		t.Fatal(err)
	}
	f.check(t, ref, 0)
}
