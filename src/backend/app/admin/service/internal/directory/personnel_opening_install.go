// 名单启用只为核准计划中的新工作建档，原工号按公司原文登记，不做开户或到岗。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// openingInstall 本次采用已核的凭据、人员和事件，不携带客户端参数。
type openingInstall struct {
	proof  string // 已核核对凭据
	person int64  // 本次采用的现档主键
	event  int64  // 同批审计事件
}

// prepareInstall 只为核准后的新工作密封本人说明，原行核对与转实共用同一引用。
func (x *openingSession) prepareInstall(plan perstore.OpeningPlan, proof string) (openingInstall, error) {
	if proof == "" || len(plan.Create) > len(x.parts) {
		return openingInstall{}, roles.ErrConflict
	}
	in, err := x.beginOpeningInstall(plan, proof)
	if err != nil {
		return in, err
	}
	// 免占凭据在人员号确定后生成，不将明文传入编制计划。
	return in, x.sealOpeningReasons(plan, in.person)
}

// sealOpeningReasons 按实际公司关联本人的免占依据。
func (x *openingSession) sealOpeningReasons(plan perstore.OpeningPlan, person int64) error {
	origins := x.openingOrigins()
	for i := range plan.Create {
		row := &plan.Create[i]
		if row.Job.Exempt {
			y := origins[row.Origin]
			if y == nil || row.Job.Reason != y.origin {
				return roles.ErrConflict
			}
			if err := y.sealOpeningReason(person, &row.Job); err != nil {
				return err
			}
		}
	}
	return nil
}

// installOpening 只为核准计划中的新增工作建档，原在职缺项不重写。
func (x *openingSession) installOpening(plan perstore.OpeningPlan, in openingInstall) error {
	var err error
	if err = x.installOpeningRows(plan, in); err != nil {
		return err
	}
	if err = x.openingFillPay(plan, in); err != nil {
		return err
	}
	return x.installOpeningProfile(plan, in)
}

// installOpeningProfile 新工作先接入既有资料的独立用途，缺项再按全部工作一次补足。
func (x *openingSession) installOpeningProfile(plan perstore.OpeningPlan, in openingInstall) error {
	if x.frozen.Person > 0 && len(plan.Create) > 0 {
		q := data.ProfileWorkQuery{Tenant: x.lookup.Tenant, Person: in.person, At: x.Now}
		if err := q.ShareOpening(x.ctx, x.Tx, x.rev.ID, len(plan.Create)); err != nil {
			return err
		}
	}
	// 仅在资料确有缺项时采用现值，完整档案不重写。
	if plan.Add == (perstore.OpeningProfile{}) {
		return nil
	}
	if err := x.openingProfileAdd(in.person, plan.Add); err != nil {
		return err
	}
	return x.recordOpeningIdentity(in, plan.Add)
}

// recordOpeningIdentity 仅独立核准并实际采用的号码生成归属，未交号码和原有档案均不补造证据。
func (x *openingSession) recordOpeningIdentity(in openingInstall, add perstore.OpeningProfile) error {
	if add.Document == "" {
		return nil
	}
	kind := per.DocumentKind(x.row.Values["证件类型"])
	marker, err := x.vault.Keys.DocumentMarker(kind, []byte(x.row.Values["证件号码"]))
	if err != nil || marker != add.Document {
		return roles.ErrConflict
	}
	// 现值缺失不代表核准归属已撤销，锁内复核过的原证据保持原样。
	if x.retained && x.frozen.Person == in.person {
		return nil
	}
	return x.Tx.HcmPerIdentifier.Create().SetTenantID(x.lookup.Tenant).SetOriginBookID(x.lookup.Book).
		SetRevisionID(x.rev.ID).SetPersonID(in.person).SetKind("VERIFIED").SetNamespace(kind).
		SetSourceKey("opening").SetValueKey(marker).SetValidFrom(x.Now).SetProofRef(in.proof).Exec(x.ctx)
}

// beginOpeningInstall 先记同批事件，再按计划确定本人现档。
func (x *openingSession) beginOpeningInstall(plan perstore.OpeningPlan, proof string) (openingInstall, error) {
	event, err := x.log(x.command, x.command.ObjectKey, workLog{Before: x.rev.Version, After: x.rev.Version + 1, Receipt: x.group.ID})
	if err != nil {
		return openingInstall{}, err
	}
	// 现档由原身份和本次计划共同确定，缺失即回滚。
	p, err := x.openingInstallPerson(plan, proof)
	if err != nil {
		return openingInstall{}, err
	}
	return openingInstall{proof: proof, person: p.ID, event: event}, nil
}

// openingProfileAdd 在锁内重算完整在职用途后只补缺失资料。
func (x *openingSession) openingProfileAdd(person int64, add perstore.OpeningProfile) error {
	uses, err := x.openingUses(person)
	if err != nil {
		return err
	}
	return x.openingProfile(person, add, uses)
}

// openingInstallPerson 在册补缺复用有效现档，首次建档须整组新增。
func (x *openingSession) openingInstallPerson(plan perstore.OpeningPlan, proof string) (*ent.HcmPerPerson, error) {
	if x.frozen.Person > 0 {
		p, err := x.openingActivePerson(x.frozen.Person)
		if err != nil || p.PersonKey != x.frozen.Subject {
			return nil, roles.ErrConflict
		}
		return p, nil
	}
	if len(plan.Create) != len(x.parts) {
		return nil, roles.ErrConflict
	}
	return x.openingPerson(proof)
}

// installOpeningRows 按来源只新增计划已核准的公司工作。
func (x *openingSession) installOpeningRows(plan perstore.OpeningPlan, in openingInstall) error {
	byOrigin := x.openingOrigins()
	for _, row := range plan.Create {
		y := byOrigin[row.Origin]
		if y == nil {
			return roles.ErrConflict
		}
		delete(byOrigin, row.Origin)
		if err := y.installOpeningRow(row, in); err != nil {
			return err
		}
	}
	return nil
}

// installOpeningRow 在所属公司原单事务内建立工作、主岗和首版待遇。
func (y *openingSession) installOpeningRow(row perstore.OpeningRow, in openingInstall) error {
	rows := y.openingRows(row, in.proof, in.person, in.event)
	if err := y.openingTerms(&rows, row); err != nil {
		return err
	}
	emp, segment, err := rows.Insert(y.ctx, y.Tx)
	if err != nil {
		return err
	}
	return y.installOpeningDetails(rows, emp, segment)
}

// openingOrigins 按来源关联每行的实际公司。
func (x *openingSession) openingOrigins() map[string]*openingSession {
	byOrigin := map[string]*openingSession{}
	for _, y := range x.parts {
		byOrigin[y.origin] = y
	}
	return byOrigin
}

// installOpeningDetails 原号归属和首版待遇均不可晚于实占。
func (x *openingSession) installOpeningDetails(rows perstore.OnboardRows, emp, segment int64) error {
	var err error
	if err = x.openingOwner(rows, emp); err != nil {
		return err
	}
	if err = x.openingPay(rows, emp); err != nil {
		return err
	}
	if err = x.openingDate(emp); err != nil {
		return err
	}
	return x.openingBasis(rows, emp, segment)
}

// openingPerson 先按核准企业序列取号，同事务失败时一并撤销。
func (x *openingSession) openingPerson(proof string) (*ent.HcmPerPerson, error) {
	n, err := perstore.NextNumber(x.ctx, x.Tx, x.rule.Rule)
	if err != nil {
		return nil, err
	}
	return x.Tx.HcmPerPerson.Create().SetTenantID(x.lookup.Tenant).SetOriginBookID(x.lookup.Book).SetRevisionID(x.rev.ID).
		SetPersonKey(x.frozen.Subject).SetPersonNo(n).SetDisplayName(x.row.Values["姓名"]).SetState("ACTIVE").SetProofRef(proof).Save(x.ctx)
}

// openingRows 实际雇主、岗位和工资责任均来自同一启用日的双签依据。
func (x *openingSession) openingRows(row perstore.OpeningRow, proof string, person, event int64) perstore.OnboardRows {
	p, d := x.post, x.duty
	return perstore.OnboardRows{Tenant: x.lookup.Tenant, Book: x.lookup.Book, Revision: x.rev.ID, PersonID: person, EventID: event, OrgID: p.OrgID, Day: x.rule.Day, Company: p.EmployerKey,
		Relation: x.row.IssueTerms().Arrangement.Relation, Proof: proof, Status: "REGULAR", StaffNo: row.Number, EmploymentNo: fmt.Sprintf("opening-%d-%d", x.rev.ID, x.row.Line), Segment: row.Job.Job, Worksite: d.Worksite,
		Zone: x.rule.Zone, Position: p.PositionKey, Share: "1", FTE: row.Job.FTE, Quota: row.Job.Quota, Occupancy: row.Job.Job, PayGroup: d.PayGroup, Payor: d.Payor, Currency: d.Currency}
}

// openingOwner 原号建立公司主号和工作主号两种用途，不生成新号预留。
func (x *openingSession) openingOwner(r perstore.OnboardRows, emp int64) error {
	owner, err := x.Tx.HcmPerStaffOwner.Create().SetTenantID(r.Tenant).SetCompanyKey(r.Company).SetStaffNo(r.StaffNo).SetSubjectKey(x.frozen.Subject).SetProofKey(r.Proof).SetRevisionID(r.Revision).Save(x.ctx)
	if err != nil {
		return err
	}
	id, err := x.Tx.HcmPerIdentifier.Query().Where(i.TenantID(r.Tenant), i.RevisionID(r.Revision), i.Kind("STAFF"), i.Namespace(r.Company), i.PersonID(r.PersonID)).OnlyID(x.ctx)
	if err != nil {
		return err
	}
	// 同号作用于不同对象，工作用途必须绑定实际标识。
	makeUse := func(kind string) *ent.HcmPerStaffUseCreate {
		return x.Tx.HcmPerStaffUse.Create().SetTenantID(r.Tenant).SetOriginBookID(r.Book).SetCompanyKey(r.Company).SetRole(kind).
			SetPersonID(r.PersonID).SetOwnerID(owner.ID).SetRevisionID(r.Revision).SetValidFrom(r.Day)
	}
	return x.Tx.HcmPerStaffUse.CreateBulk(makeUse("COMPANY"), makeUse("WORK").SetIdentifierID(id).SetEmploymentID(emp)).Exec(x.ctx)
}

// openingPay 只将已冻结的工资金额交给共用密封服务。
func (x *openingSession) openingPay(r perstore.OnboardRows, emp int64) error {
	u := data.SecretUse{Tenant: r.Tenant, Book: r.Book, Command: x.command.ID, Case: x.rev.CaseID, Person: r.PersonID, Company: r.Company, Subject: x.frozen.Subject, Scope: fmt.Sprintf("pay:%d", emp)}
	pay := data.FirstPay{Use: u, Employment: emp, Policy: x.duty.Payroll.ID, Group: r.PayGroup, Currency: r.Currency, Unit: x.duty.Unit, Amount: x.row.Values["工资金额"], Proof: r.Proof}
	_, err := pay.Install(x.ctx, x.Tx, x.vault)

	return err
}

// openingBasis 原始政策逐项引用，不能以工资组合代替岗位版本。
func (x *openingSession) openingBasis(r perstore.OnboardRows, emp, segment int64) error {
	post, err := x.Tx.HcmPerPolicy.Get(x.ctx, x.post.PolicyID)
	if err != nil {
		return err
	}
	origin := perstore.OpeningPay{Rows: r, Job: emp, Segment: segment, Line: x.line, GroupDigest: x.group.Digest, Check: x.command.ID, Post: x.post, Enable: x.rule.Enable, Duty: x.duty}
	var rows []*ent.HcmPerBasisCreate
	for _, item := range x.openingPolicies(r, post) {
		row := x.Tx.HcmPerBasis.Create()
		if err := origin.Stamp(row, item.policy, item.kind, item.key); err != nil {
			return err
		}
		rows = append(rows, row)
	}
	return x.Tx.HcmPerBasis.CreateBulk(rows...).Exec(x.ctx)
}

// openingPolicyRow 任职与工资责任分别指向各自核准的版本。
type openingPolicyRow struct {
	policy    *ent.HcmPerPolicy // 实际核准政策
	kind, key string            // 引用类别和对象
}

// openingPolicies 六项责任沿用正式入职的职责清单。
func (x *openingSession) openingPolicies(r perstore.OnboardRows, post *ent.HcmPerPolicy) []openingPolicyRow {
	rows := []openingPolicyRow{{post, "ORG", fmt.Sprint(r.OrgID)}, {post, "POSITION", r.Position}, {post, "QUOTA", r.Quota},
		{x.duty.Payroll, "PAY_GROUP", r.PayGroup}, {x.duty.Duty, "COST", x.duty.Center}}
	for _, rule := range (&localEntry{proofRow: x.duty.EntryProof}).duties(orgfacts.Assignment{}) {
		rows = append(rows, openingPolicyRow{x.duty.Duty, "RESPONSIBILITY", rule.Duty})
	}
	return rows
}
