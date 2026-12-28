// 正式发单沿用本人开户、独立通知、受控安排、原单草稿和人员归根。
package service

import (
	"context"
	"crypto/rand"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	post "go-wind-admin/app/admin/service/internal/data/ent/hcmperpostversion"
	seg "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	rev "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"strconv"
	"time"
)

// Issue 本次原件、本人和核实版须完全相同。
func (x *intakeIssuer) Issue(ctx context.Context, q HireOrder) (perstore.ImportReceipt, error) {
	if q.Mode != "SELF" || q.RequestID != x.attempt.Ref.Attempt || q.Registration != x.reg.RegKey || q.Row.Sum() != x.row.Sum() {
		return perstore.ImportReceipt{}, roles.ErrConflict
	}
	terms, err := x.terms(ctx)
	if err != nil {
		return perstore.ImportReceipt{}, err
	}
	v, err := x.entry(ctx)
	if err != nil {
		return perstore.ImportReceipt{}, err
	}
	// 原单、开户、通知和本行凭据在本次登记事务中提交。
	id, err := data.IssueEntry(ctx, x.tx, v, x.seal(v, terms))
	if err != nil {
		return perstore.ImportReceipt{}, err
	}
	return x.acceptDraft(ctx, id, v.Registration.Command)
}

// acceptDraft 绑定实际产生的草稿。
func (x *intakeIssuer) acceptDraft(ctx context.Context, id, cmd int64) (perstore.ImportReceipt, error) {
	r, err := x.tx.HcmRevision.Query().Where(rev.TenantID(x.reg.TenantID), rev.CaseID(id), rev.ApprovalState("DRAFT")).OnlyID(ctx)
	if err != nil {
		return perstore.ImportReceipt{}, err
	}
	out := x.receipt(id, r, cmd)
	return out, x.accept(ctx, out)
}

// entry 授权范围和本人关联取自真实预发号。
func (x *intakeIssuer) entry(ctx context.Context) (data.EntryIssue, error) {
	a, p := x.job.Repo.Store.Session, x.job.Intake.Upload
	key := x.attempt.Ref
	cmd, err := x.tx.HcmCommand.Create().SetTenantID(p.Tenant).SetBookID(p.Book).SetActorKey(p.Actor).SetActionCode("PER_ENTRY_ISSUE").
		SetObjectKey(x.reg.RegKey).SetRequestKey(key.Attempt).SetRequestDigest(key.Digest).SetTraceID(rand.Text()).SetOutcome("ACCEPTED").SetResultRef(fmt.Sprint(key.Group)).Save(ctx)
	if err != nil {
		return data.EntryIssue{}, err
	}
	g := data.EntryRegistration{Tenant: a.TenantID, Book: p.Book, Issuer: a.MembershipID, Company: x.job.Company, Command: cmd.ID, Key: x.reg.RegKey, Subject: x.reg.SubjectKey,
		VerifiedRef: x.intakeProof(cmd.ID), BodyDigest: key.Digest, ScopeDigest: x.reg.ScopeDigest, Login: x.login, Name: x.row.Values["姓名"], At: x.at.Now}
	// 不预建人员，原单只关联待核主体。
	g.AfterVerified = func(ctx context.Context, tx *ent.Tx, v data.VerifiedEntry) error {
		return (perstore.DocketLink{Tenant: p.Tenant, Registration: v.ID, Version: v.Version, Revision: v.Revision}).Associate(ctx, tx)
	}
	return x.writable(ctx, g)
}

// intakeProof 逐人核实随发单事务留存经办命令和登记引用，普通登记沿用原引用。
func (x *intakeIssuer) intakeProof(command int64) string {
	if x.k.Match.Verified > 0 {
		return fmt.Sprintf("intake:new:%d:%d", x.reg.ID, command)
	}
	return fmt.Sprintf("registration:%d", x.reg.ID)
}

// writable 本人只填写经当前正式矩阵允许的字段。
func (x *intakeIssuer) writable(ctx context.Context, g data.EntryRegistration) (data.EntryIssue, error) {
	store, err := strconv.ParseUint(x.job.Intake.Lookup.Store, 10, 32)
	if err != nil {
		return data.EntryIssue{}, roles.ErrInvalid
	}
	f, err := perstore.LoadFieldVersions(ctx, x.tx.Client(), x.reg.TenantID, []string{x.job.Company})
	if err != nil {
		return data.EntryIssue{}, err
	}
	policy, ok := f.Resolve(x.job.Company, int64(store))
	if !ok {
		return data.EntryIssue{}, roles.ErrForbidden
	}
	// 工资和安排不交给本人修改。
	v := data.EntryIssue{Registration: g, Binding: x.job.Intake.Upload.Binding, Store: uint32(store), Start: x.row.Values["入职日期"], Mode: "SELF"}
	for _, field := range []string{"name", "phone", "identity.kind", "identity.number", "identity.photo", "bank.name", "bank.number", "bank.photo"} {
		if policy.Matrix.Allows("selfFill", field, true) {
			v.Writable = append(v.Writable, field)
		}
	}
	return v, nil
}

// seal 导入保留待补上级，受控原件核验按发单实际登记及通知回指。
func (x *intakeIssuer) seal(v data.EntryIssue, t per.IssueTerms) data.SealEntry {
	return func(ctx context.Context, tx *ent.Tx, id int64) (data.EntryRefs, error) {
		u, err := v.Registration.IssueUse(ctx, tx, id)
		if err != nil {
			return data.EntryRefs{}, err
		}
		m := ProfileMaterials{Store: x.job.Repo.Store, Use: u}
		ref, err := m.record(ctx, tx, "OFFER", t)
		return data.EntryRefs{Offer: ref.ID}, err
	}
}

// terms 入职日的工资单位、公司、工作地点及所属部门必须由正式版本核定。
func (x *intakeIssuer) terms(ctx context.Context) (per.IssueTerms, error) {
	v, q := x.row.Values, x.job.Intake.Lookup
	day, err := time.Parse(time.DateOnly, v["入职日期"])
	if err != nil {
		return per.IssueTerms{}, roles.ErrInvalid
	}
	q.Day = day
	duty, err := q.Duty(ctx, x.tx.Client(), perstore.DutyRequest{Company: x.job.Company, Group: v["工资组"]})
	if err != nil {
		return per.IssueTerms{}, err
	}
	pos, err := x.position(ctx, q)
	if err != nil {
		return per.IssueTerms{}, err
	}
	// 不保留未选人员列表，避免将可选上级当成已确定的事实。
	t := x.importTerms(duty)
	t.Arrangement, err = pos.ArrangeImport(ctx, x.tx, t)
	return t, err
}

// importTerms 已通过新版列核对的入职安排。
func (x *intakeIssuer) importTerms(d *perstore.DutyFacts) per.IssueTerms {
	v := x.row.Values
	relation := map[string]string{"全职": "FULL_TIME", "兼职工": "PART_TIME", "实习": "INTERN", "劳务": "LABOR"}
	a := per.EntryArrangement{Company: x.job.Company, Store: v["门店"], Position: v["岗位"], Relation: relation[v["用工类型"]], Start: v["入职日期"], TrialUntil: v["试用期结束日期"], PayAmount: v["工资金额"]}
	t := per.IssueTerms{Arrangement: a, PayGroup: v["工资组"], Currency: d.Currency, Unit: d.Unit, NoTrial: v["没有试用期"] == "是", Capacity: "COUNT"}
	if v["是否占用编制"] == "否" {
		t.Capacity, t.Reason = "EXEMPT", v["不占用的原因"]
	}
	return t
}

// position 唯一匹配的直接上级才自动带出，同店其他人不作默认选择。
func (x *intakeIssuer) position(ctx context.Context, q perstore.Lookup) (data.IssuePosition, error) {
	store, err := strconv.ParseInt(q.Store, 10, 64)
	if err != nil {
		return data.IssuePosition{}, roles.ErrInvalid
	}
	row, err := x.tx.HcmPerPostVersion.Query().Where(post.TenantID(q.Tenant), post.BookID(q.Book), post.EmployerKey(x.job.Company), post.OrgID(store), post.ReplacedByIsNil(),
		post.PositionKey(x.row.Values["岗位"]), post.ValidFromLTE(q.Day), post.Or(post.ValidUntilIsNil(), post.ValidUntilGT(q.Day))).Only(ctx)
	if err != nil {
		return data.IssuePosition{}, err
	}
	p := data.IssuePosition{Tenant: q.Tenant, Book: q.Book, Store: store, Subject: x.reg.SubjectKey, Post: row.ID}
	// 实际在职及本人排除均由共用岗位核对完成。
	if row.ReportsTo != nil {
		p.Segments, err = x.tx.HcmPerSegment.Query().Where(seg.TenantID(q.Tenant), seg.OrgID(store), seg.PositionKey(*row.ReportsTo), seg.ReplacedByIsNil(),
			seg.ValidFromLTE(q.Day), seg.Or(seg.ValidUntilIsNil(), seg.ValidUntilGT(q.Day))).IDs(ctx)
	}
	return p, err
}
