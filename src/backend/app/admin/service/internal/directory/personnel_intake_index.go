// 正式预检只按企业登记和原始组键取前件，不以表格姓名代替本人。
package directory

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data/ent"
	grp "go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	line "go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	reg "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/perselect"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
	"strconv"
)

// IntakeEvidence 在本次原件事务完成当前权限、签认登记和历史组的映射。
func (j IntakeJob) IntakeEvidence(ctx context.Context, tx *ent.Tx, rows []perfile.Row) (e ImportEvidence, err error) {
	x, err := j.current(ctx, tx)
	if err != nil {
		return e, err
	}
	regs, err := j.registrations(x, rows)
	if err != nil {
		return e, err
	}
	permit := x.intakePermit()
	idx := ImportIndex{Tenant: j.Intake.Upload.Tenant, Receive: j.Intake.Upload.Book, Facts: map[int]perfile.ImportIdentity{}, Reviews: map[int]ImportReview{}}
	e.Permits = map[int]ImportPermit{}
	// 登记和资料权限都按物理行绑定，不依赖原表顺序。
	for _, r := range rows {
		permit.Request.Group = r.Values["工资组"]
		e.Permits[r.Line] = permit
		idx.addIntake(r, regs[r.Values["入职登记号"]], j)
	}
	idx.History, err = x.intakeHistory(regs)
	e.Index = idx
	return e, err
}

// intakePermit 与导出共用单份文件授权的领域转换。
func (x *importSession) intakePermit() ImportPermit {
	s := rosterSession{access: x.access}
	p := ImportPermit{Request: x.access.q}
	p.Org, _ = strconv.ParseInt(x.store, 10, 64)
	p.Request.Objects = []string{x.object}
	for _, f := range s.filePermits("import") {
		if f.row.ObjectID == x.object && f.row.Key == x.store {
			p.Grants = append(p.Grants, f.grant(p.Request))
		}
	}
	return p
}

// registrations 只接受当前经办和本次模板所签发的原号。
func (j IntakeJob) registrations(x *importSession, rows []perfile.Row) (map[string]*ent.HcmPerRegistration, error) {
	keys := make([]string, len(rows))
	for i, r := range rows {
		keys[i] = r.Values["入职登记号"]
	}
	p := j.Intake.Upload
	src, err := x.Tx.HcmPerRegistration.Query().Where(reg.TenantID(p.Tenant), reg.IssueBookID(p.Book), reg.IssuerMember(p.Member),
		reg.TemplateID(p.Edition), reg.CompanyKey(j.Company), reg.RegKeyIn(keys...)).All(x.ctx)
	if err != nil {
		return nil, err
	}
	// 预发号在同企业唯一。
	out := map[string]*ent.HcmPerRegistration{}
	for _, r := range src {
		out[r.RegKey] = r
	}
	return out, nil
}

// IntakeSubject 预检按本次发单将要绑定的主体冻结摘要，预发登记仍只存占位键。
func IntakeSubject(r *ent.HcmPerRegistration) string {
	if r.State == "ISSUED" && r.CaseID == nil && r.SubjectKey == r.RegKey {
		return EntrySubject(r.TenantID, r.RegKey)
	}
	return r.SubjectKey
}

// addIntake 账号归属未经核实时保留逐人核实提示，不能盲目开户。
func (x ImportIndex) addIntake(r perfile.Row, reg *ent.HcmPerRegistration, j IntakeJob) {
	v := r.Values
	if problems := j.mismatches(v, reg != nil); len(problems) > 0 {
		x.Reviews[r.Line] = ImportReview{Problems: problems}
		return
	}
	x.Facts[r.Line] = perfile.ImportIdentity{Book: reg.IssueBookID, RegKey: reg.RegKey, Company: j.Company, Subject: IntakeSubject(reg)}
	x.Reviews[r.Line] = ImportReview{RegistrationID: reg.ID, Checked: reg.State == "ISSUED" || reg.State == "VERIFIED" && reg.CaseID != nil, VerifyPerson: reg.AliasID != nil || v["登录账号"] != "", NeedSupervisor: true}
}

// mismatches 列出与本次模板对不上的列。查不到的登记号一律同样提示，不说明它是否属于别处。
func (j IntakeJob) mismatches(v map[string]string, issued bool) []perfile.Issue {
	fields := importColumns(perfile.HireLayout)
	var out []perfile.Issue
	if !issued {
		out = append(out, perfile.Issue{Column: 1, Code: "REGISTRATION"})
	}
	// 公司和门店只与模板本身比较，不查填写值是否存在。
	if v["公司"] != j.Company {
		out = append(out, perfile.Issue{Column: slices.Index(fields, "company") + 1, Code: "TEMPLATE"})
	}
	if v["门店"] != j.Intake.Lookup.Store {
		out = append(out, perfile.Issue{Column: slices.Index(fields, "store") + 1, Code: "TEMPLATE"})
	}
	return out
}

// intakeHistory 已有原单却缺少组依据时保持待核，不能认作空登记。
func (x *importSession) intakeHistory(regs map[string]*ent.HcmPerRegistration) (map[string]perselect.PriorLine, error) {
	tenant := x.access.q.Tenant
	out := map[string]perselect.PriorLine{}
	ids := make([]int64, 0, len(regs))
	for _, r := range regs {
		ids = append(ids, r.ID)
		if r.CaseID == nil {
			out[(perfile.ImportIdentity{RegKey: r.RegKey}).Origin(tenant)] = perselect.PriorLine{}
		}
	}
	// 每个登记只依赖持久化前件，绝不使用请求里的原组号。
	rows, err := x.Tx.HcmPerImportLine.Query().Where(line.TenantID(tenant), line.RegistrationIDIn(ids...)).Order(ent.Asc(line.FieldID)).All(x.ctx)
	if err != nil {
		return nil, err
	}
	return out, x.intakePrior(out, rows)
}

// intakePrior 按原行保存实际尝试。选取后仍要用完整账本核对命令和修订。
func (x *importSession) intakePrior(out map[string]perselect.PriorLine, rows []*ent.HcmPerImportLine) error {
	ids := intakeGroupIDs(rows)
	groups, err := x.Tx.HcmPerGroup.Query().Where(grp.TenantID(x.access.q.Tenant), grp.IDIn(ids...)).All(x.ctx)
	if err != nil {
		return err
	}
	byID := map[int64]*ent.HcmPerGroup{}
	for _, g := range groups {
		byID[g.ID] = g
	}
	// 不接受来自其他组的登记凭据。
	for _, v := range rows {
		g := byID[v.GroupID]
		if g == nil || g.BatchID != v.BatchID || v.BookID != g.BookID {
			return roles.ErrConflict
		}
		h := perselect.LineHistory{Group: g.GroupKey, Digest: g.Digest, Attempt: v.AttemptKey, State: g.State, Count: 1}
		out[g.GroupKey] = perselect.PriorLine{ID: v.ID, Record: h}
	}
	return nil
}

// DownloadIssues 独立核对下载资格，拒绝将预检视作下载权。
func (j IntakeJob) DownloadIssues(ctx context.Context) error {
	return j.Access.fileAction(ctx, j.Object, fileAccess{"import_download", false}, func(x *importSession) error {
		if x.objectKey() != j.Intake.Scope {
			return roles.ErrForbidden
		}
		return nil
	})
}

// intakeGroupIDs 只查原行所指的组。
func intakeGroupIDs(rows []*ent.HcmPerImportLine) []int64 {
	ids := make([]int64, len(rows))
	for i, v := range rows {
		ids[i] = v.GroupID
	}
	return ids
}
