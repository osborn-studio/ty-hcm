// 补缺待遇在同一事务批量核对工作和主岗，再分批写入首版待遇与期限轴。
package data

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpay"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// FirstPayList 只承载同一人同一账套的缺薪工作，避免在循环中逐份查库。
type FirstPayList []FirstPay

// firstPayPlan 保存已核工作、主岗、起日和核准责任，等待同事务写入。
type firstPayPlan struct {
	item     FirstPay              // 本次待写待遇
	job      *ent.HcmPerEmployment // 已锁工作
	seg      *ent.HcmPerSegment    // 当前主岗
	duty     *perstore.DutyFacts   // 核准责任与工资组合
	relation *ent.HcmPerTerm       // 既有原用工关系期限轴
}

// planTerms 记录批量写入后每份待遇对应的两条期限轴。
type planTerms struct {
	basis, relation *ent.HcmPerTerm
}

// dutyKey 同一账套、门店、起日、雇主和组合只查一次核准政策。
type dutyKey struct {
	book    int64
	store   string
	day     string
	company string
	group   string
	policy  int64
}

// Install 批量复核缺薪工作并写入首版待遇；任一校验失败整笔回滚。
func (a FirstPayList) Install(ctx context.Context, tx *ent.Tx, repo SecretRepo) ([]FirstPayResult, error) {
	if len(a) == 0 {
		return nil, nil
	}
	if err := a.ready(tx, repo); err != nil {
		return nil, err
	}
	// 先锁全部工作并排除已有待遇，再读取主岗与政策。
	jobs, err := a.lockJobs(ctx, tx)
	if err != nil {
		return nil, err
	}
	if err = a.noExisting(ctx, tx); err != nil {
		return nil, err
	}
	plans, err := a.plan(ctx, tx, jobs)
	if err != nil {
		return nil, err
	}
	return a.store(ctx, tx, repo, plans)
}

// ready 校验事务、资料库和整批输入，避免不完整计划进入查询。
func (a FirstPayList) ready(tx *ent.Tx, repo SecretRepo) error {
	if tx == nil || repo.Keys == nil {
		return roles.ErrInvalid
	}
	return a.validate()
}

// validate 同一人同一账套且工作量不重复，金额原文逐条校验。
func (a FirstPayList) validate() error {
	first := a[0].Use
	seen := map[int64]bool{}
	for i := range a {
		// 单笔输入格式与工作量不能交给后续查询才发现。
		if err := a[i].validateInput(); err != nil {
			return err
		}
		u := a[i].Use
		if u.Tenant != first.Tenant || u.Book != first.Book || u.Person != first.Person || seen[a[i].Employment] {
			return roles.ErrInvalid
		}
		seen[a[i].Employment] = true
	}
	return nil
}

// validateInput 复用首版待遇的金额、凭据和用途下限。
func (a FirstPay) validateInput() error {
	if a.Employment <= 0 || a.Use.Person <= 0 || a.Proof == "" || a.Policy <= 0 || a.Use.Tenant <= 0 || a.Use.Book <= 0 || a.Use.Company == "" {
		return roles.ErrInvalid
	}
	_, err := per.EntryAmount(a.Amount)
	return err
}

// lockJobs 一次锁定同一人的全部缺薪工作，再逐一核对雇主归属。
func (a FirstPayList) lockJobs(ctx context.Context, tx *ent.Tx) (map[int64]*ent.HcmPerEmployment, error) {
	ids, companies := a.jobKeys()
	u := a[0].Use
	rows, err := tx.HcmPerEmployment.Query().Where(e.TenantID(u.Tenant), e.OriginBookID(u.Book), e.PersonID(u.Person),
		e.IDIn(ids...), e.EmployerKeyIn(companies...)).Order(ent.Asc(e.FieldID)).ForUpdate().All(ctx)
	if err != nil || len(rows) != len(ids) {
		return nil, roles.ErrConflict
	}
	jobs := map[int64]*ent.HcmPerEmployment{}
	for _, row := range rows {
		jobs[row.ID] = row
	}
	for i := range a {
		// 工作、雇主和本单公司必须一一对应。
		job := jobs[a[i].Employment]
		if job == nil || job.EmployerKey != a[i].Use.Company || job.PersonID != a[i].Use.Person {
			return nil, roles.ErrConflict
		}
	}
	return jobs, nil
}

// jobKeys 汇总工作编号与公司键用于一次批量锁定。
func (a FirstPayList) jobKeys() ([]int64, []string) {
	ids, companies := make([]int64, 0, len(a)), make([]string, 0, len(a))
	seen := map[string]bool{}
	for i := range a {
		ids = append(ids, a[i].Employment)
		// 同一公司只纳入一次查询条件。
		if !seen[a[i].Use.Company] {
			seen[a[i].Use.Company] = true
			companies = append(companies, a[i].Use.Company)
		}
	}
	return ids, companies
}

// noExisting 一次核对全部工作是否已有任一待遇版，防止重复首版。
func (a FirstPayList) noExisting(ctx context.Context, tx *ent.Tx) error {
	ids, _ := a.jobKeys()
	exists, err := tx.HcmPerPay.Query().Where(p.TenantID(a[0].Use.Tenant), p.EmploymentIDIn(ids...)).Exist(ctx)
	if err != nil {
		return err
	}
	if exists {
		return roles.ErrConflict
	}
	return nil
}

// plan 批量读主岗并建立待写计划，所有查询均在计划数组外完成。
func (a FirstPayList) plan(ctx context.Context, tx *ent.Tx, jobs map[int64]*ent.HcmPerEmployment) ([]firstPayPlan, error) {
	segs, err := a.segments(ctx, tx, jobs)
	if err != nil {
		return nil, err
	}
	plans, err := a.matched(jobs, segs)
	if err != nil {
		return nil, err
	}
	// 继承原关系期限轴，再按同政策上下文缓存核准责任。
	if err = a.bindRelations(ctx, tx, plans); err != nil {
		return nil, err
	}
	if err = a.bindDuties(ctx, tx, plans); err != nil {
		return nil, err
	}
	return plans, nil
}

// bindRelations 一次取回既有原用工关系期限轴，补薪不得重复建立。
func (a FirstPayList) bindRelations(ctx context.Context, tx *ent.Tx, plans []firstPayPlan) error {
	ids, _ := a.jobKeys()
	rows, err := tx.HcmPerTerm.Query().Where(hcmperterm.EmploymentIDIn(ids...), hcmperterm.Axis("RELATION"),
		hcmperterm.ValidUntilIsNil()).Order(ent.Asc(hcmperterm.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	found := map[int64]*ent.HcmPerTerm{}
	for _, row := range rows {
		// 同一工作只能有一条现行用工关系轴。
		if found[row.EmploymentID] != nil {
			return roles.ErrConflict
		}
		found[row.EmploymentID] = row
	}
	for i := range plans {
		plans[i].relation = found[plans[i].job.ID]
	}
	return nil
}

// segments 一次读取全部工作的当前主岗，不按工作逐条查询。
func (a FirstPayList) segments(ctx context.Context, tx *ent.Tx, jobs map[int64]*ent.HcmPerEmployment) (map[int64][]*ent.HcmPerSegment, error) {
	ids, _ := a.jobKeys()
	rows, err := tx.HcmPerSegment.Query().Where(s.TenantID(a[0].Use.Tenant), s.EmploymentIDIn(ids...), s.Kind("PRIMARY"),
		s.ReplacedByIsNil()).Order(ent.Asc(s.FieldID)).ForShare().All(ctx)
	if err != nil {
		return nil, err
	}
	out := map[int64][]*ent.HcmPerSegment{}
	for _, row := range rows {
		// 历史主岗只保留给对应工作内存筛选。
		out[row.EmploymentID] = append(out[row.EmploymentID], row)
	}
	return out, nil
}

// matched 按起日、修订、工资组和币种在内存中逐份匹配唯一主岗。
func (a FirstPayList) matched(jobs map[int64]*ent.HcmPerEmployment, segs map[int64][]*ent.HcmPerSegment) ([]firstPayPlan, error) {
	plans := make([]firstPayPlan, len(a))
	for i := range a {
		job := jobs[a[i].Employment]
		a[i].Since = a[i].payFrom(job)
		seg, err := matchSegment(segs[job.ID], job, a[i])
		if err != nil {
			return nil, err
		}
		plans[i] = firstPayPlan{item: a[i], job: job, seg: seg}
	}
	return plans, nil
}

// matchSegment 唯一命中当前主岗，缺版或多段重叠都不能任取一份。
func matchSegment(rows []*ent.HcmPerSegment, job *ent.HcmPerEmployment, item FirstPay) (*ent.HcmPerSegment, error) {
	var out *ent.HcmPerSegment
	for _, row := range rows {
		// 只接受在补缺起日有效且修订、工资组、币种均一致的主岗。
		if row.RevisionID != job.RevisionID || row.ValidFrom.After(item.Since) || row.ValidUntil != nil && !row.ValidUntil.After(item.Since) {
			continue
		}
		// 工资组和币种还必须与名单同行。
		if row.PayGroup != item.Group || row.Currency != item.Currency {
			continue
		}
		// 同一工作匹配到多段当前主岗时不能任取。
		if out != nil {
			return nil, roles.ErrConflict
		}
		out = row
	}
	// 缺失符合条件的主岗直接拒绝。
	if out == nil {
		return nil, roles.ErrConflict
	}
	return out, nil
}

// bindDuties 同政策上下文只读一次，逐份核对工资组合、发薪方和期限。
func (a FirstPayList) bindDuties(ctx context.Context, tx *ent.Tx, plans []firstPayPlan) error {
	cache := map[dutyKey]*perstore.DutyFacts{}
	for i := range plans {
		// 相同门店与起日的核准责任已缓存，避免逐份重复查询。
		key := planDutyKey(plans[i])
		facts := cache[key]
		if facts == nil {
			loaded, err := loadDuty(ctx, tx, plans[i])
			if err != nil {
				return err
			}
			facts = loaded
			cache[key] = facts
		}
		// 每份工作都以同起日政策核对组合、币种、单位和发薪方。
		if err := checkDuty(plans[i], facts); err != nil {
			return err
		}
		plans[i].duty = facts
	}
	return nil
}

// planDutyKey 只按影响政策的账套、门店、起日、雇主和组合缓存。
func planDutyKey(p firstPayPlan) dutyKey {
	return dutyKey{book: p.item.Use.Book, store: strconv.FormatInt(p.seg.OrgID, 10), day: p.item.Since.Format(time.DateOnly),
		company: p.item.Use.Company, group: p.item.Group, policy: p.item.Policy}
}

// loadDuty 读取该起日唯一核准的责任与工资组合。
func loadDuty(ctx context.Context, tx *ent.Tx, p firstPayPlan) (*perstore.DutyFacts, error) {
	q := perstore.Lookup{Tenant: p.job.TenantID, Book: p.job.OriginBookID, Store: strconv.FormatInt(p.seg.OrgID, 10), Day: p.item.Since}
	return q.Duty(ctx, tx.Client(), perstore.DutyRequest{Company: p.job.EmployerKey, Group: p.item.Group})
}

// checkDuty 与单笔首版相同地核对政策版本、发薪主体和工资组合期限。
func checkDuty(p firstPayPlan, facts *perstore.DutyFacts) error {
	if facts == nil || facts.Payroll.ID != p.item.Policy || facts.Currency != p.item.Currency || facts.Unit != p.item.Unit || facts.Payor != p.seg.PayorKey {
		return roles.ErrConflict
	}
	for _, row := range []*ent.HcmPerPolicy{facts.Payroll, facts.Duty} {
		// 有限期政策不能覆盖到工作止日之外。
		if row.ValidUntil != nil && (p.job.ValidUntil == nil || p.job.ValidUntil.After(*row.ValidUntil)) {
			return roles.ErrConflict
		}
	}
	return nil
}

// store 逐份密闭独立金额，再批量写入首版待遇和期限轴。
func (a FirstPayList) store(ctx context.Context, tx *ent.Tx, repo SecretRepo, plans []firstPayPlan) ([]FirstPayResult, error) {
	builders := make([]*ent.HcmPerPayCreate, 0, len(plans))
	// 金额分别密封并登记独立用途，查询已在计划阶段完成。
	for i := range plans {
		ref, err := writePlanPay(ctx, tx, repo, plans[i])
		if err != nil {
			return nil, err
		}
		builders = append(builders, payBuilder(tx, plans[i], ref.ID))
	}
	// 首版待遇一次批量写入，失败由调用事务整笔回滚。
	pays, err := tx.HcmPerPay.CreateBulk(builders...).Save(ctx)
	if err != nil {
		return nil, err
	}
	// 期限轴同样批量写入并保持与首版待遇的对应。
	terms, err := createPlanTerms(ctx, tx, plans, pays)
	if err != nil {
		return nil, err
	}
	return buildPayResults(pays, plans, terms), nil
}

// writePlanPay 写入一份独立工资密文及其用途，不产生额外查询。
func writePlanPay(ctx context.Context, tx *ent.Tx, repo SecretRepo, p firstPayPlan) (SecretRef, error) {
	amount := []byte(p.item.Amount)
	defer clear(amount)
	return repo.Write(ctx, tx, SecretWrite{Use: p.item.Use, Item: "SALARY", Plain: amount})
}

// payBuilder 按单笔首版相同字段构造待写待遇。
func payBuilder(tx *ent.Tx, p firstPayPlan, amount int64) *ent.HcmPerPayCreate {
	job, item := p.job, p.item
	return tx.HcmPerPay.Create().SetTenantID(job.TenantID).SetOriginBookID(job.OriginBookID).SetRevisionID(job.RevisionID).SetEmploymentID(job.ID).
		SetPayGroup(item.Group).SetCurrency(item.Currency).SetUnitKey(item.Unit).SetPolicyID(item.Policy).SetAmountID(amount).
		SetValidFrom(item.Since).SetNillableValidUntil(job.ValidUntil)
}

// createPlanTerms 一次批量写每份待遇的工资依据，已有原关系时不重复写。
func createPlanTerms(ctx context.Context, tx *ent.Tx, plans []firstPayPlan, pays []*ent.HcmPerPay) ([]planTerms, error) {
	// 先构造全部期限轴，再统一提交。
	bulk, basisAt, relationAt := planTermBuilders(tx, plans, pays)
	rows, err := tx.HcmPerTerm.CreateBulk(bulk...).Save(ctx)
	if err != nil || len(rows) != len(bulk) {
		return nil, roles.ErrConflict
	}
	return bindPlanTerms(plans, rows, basisAt, relationAt), nil
}

// planTermBuilders 给每份首版待遇建工资依据，只给缺原关系的旧档补关系轴。
func planTermBuilders(tx *ent.Tx, plans []firstPayPlan, pays []*ent.HcmPerPay) ([]*ent.HcmPerTermCreate, []int, []int) {
	// 记录每份工作在批量结果中的下标。
	bulk := make([]*ent.HcmPerTermCreate, 0, len(plans)*2)
	basisAt, relationAt := make([]int, len(plans)), make([]int, len(plans))
	for i := range plans {
		// 工资依据始终新建；原关系轴只给缺失工作的旧档补建一次。
		basisAt[i], relationAt[i] = len(bulk), -1
		bulk = append(bulk, termBuilder(tx, plans[i], "PAY_BASIS", fmt.Sprint(pays[i].ID)))
		if plans[i].relation == nil {
			relationAt[i] = len(bulk)
			bulk = append(bulk, termBuilder(tx, plans[i], "RELATION", plans[i].job.RelationKind))
		}
	}
	return bulk, basisAt, relationAt
}

// bindPlanTerms 按写入顺序恢复每份待遇的两条期限轴。
func bindPlanTerms(plans []firstPayPlan, rows []*ent.HcmPerTerm, basisAt, relationAt []int) []planTerms {
	// 未补建的原关系沿用已锁旧轴，其余取本次新行。
	out := make([]planTerms, len(plans))
	for i := range plans {
		// 逐份绑定工资依据和原关系。
		out[i] = planTerms{basis: rows[basisAt[i]], relation: plans[i].relation}
		if relationAt[i] >= 0 {
			out[i].relation = rows[relationAt[i]]
		}
	}
	return out
}

// termBuilder 构造一条与工资版或原关系绑定的期限轴。
func termBuilder(tx *ent.Tx, p firstPayPlan, axis, value string) *ent.HcmPerTermCreate {
	job := p.job
	return tx.HcmPerTerm.Create().SetTenantID(job.TenantID).SetOriginBookID(job.OriginBookID).SetRevisionID(job.RevisionID).
		SetEmploymentID(job.ID).SetAxis(axis).SetValueKey(value).SetProofRef(p.item.Proof).
		SetValidFrom(p.item.Since).SetNillableValidUntil(job.ValidUntil)
}

// buildPayResults 保持与输入相同的顺序返回首版结果。
func buildPayResults(pays []*ent.HcmPerPay, plans []firstPayPlan, terms []planTerms) []FirstPayResult {
	out := make([]FirstPayResult, len(pays))
	for i := range pays {
		// 同一工资和两项期限轴按输入顺序一并返回。
		out[i] = FirstPayResult{Pay: pays[i], Basis: terms[i].basis, Relation: terms[i].relation}
	}
	return out
}
