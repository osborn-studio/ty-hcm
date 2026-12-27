// 名单启用只为核准计划中的新工作建档，原工号按公司原文登记，不做开户或到岗。
package directory

import (
	"fmt"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// installOpening 与入职共用工作、状态、主职和待遇的首版写入。
func (x *openingSession) installOpening(plan perstore.OpeningPlan, proof string) error {
	if len(plan.Create) != len(x.parts) || len(plan.Pay) != 0 || proof == "" {
		return roles.ErrConflict
	}
	event, err := x.log(x.command, x.command.ObjectKey, workLog{Before: x.rev.Version, After: x.rev.Version + 1, Receipt: x.group.ID})
	if err != nil {
		return err
	}
	p, err := x.openingPerson(proof)
	if err != nil {
		return err
	}
	// 工作及首个主职来自同一计划。
	return x.installGroup(plan.Create, proof, p.ID, event)
}

// installGroup 按原号来源匹配核准行，同一人的资料只建立一次。
func (x *openingSession) installGroup(create []perstore.OpeningRow, proof string, id, event int64) error {
	byOrigin := x.openingOrigins()
	var uses []data.ProfileUse
	// 每份工作分别保留公司归属和资料用途。
	for _, row := range create {
		y := byOrigin[row.Origin]
		if y == nil {
			return roles.ErrConflict
		}
		delete(byOrigin, row.Origin)
		// 实际归属由各行岗位政策决定。
		rows := y.openingRows(row, proof, id, event)
		emp, segment, err := rows.Insert(x.ctx, x.Tx)
		if err != nil {
			return err
		}
		if err = y.installOpeningDetails(rows, emp, segment); err != nil {
			return err
		}
		uses = append(uses, data.ProfileUse{Book: rows.Book, Company: rows.Company, Work: emp})
	}
	return x.openingProfile(id, uses)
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
		Relation: "FULL_TIME", Proof: proof, Status: d.Status, StaffNo: row.Number, EmploymentNo: fmt.Sprintf("opening-%d-%d", x.rev.ID, x.row.Line), Segment: row.Job.Job, Worksite: d.Worksite,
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
