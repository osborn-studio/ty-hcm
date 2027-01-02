// 同一锁内按永久号确定两份档案和全量工作，服务端生成归属去向。
package directory

import (
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// recordBasis 只保留实际归属核对范围，不冻结人员原文。
type recordBasis struct {
	From  int64        // 转出根
	To    int64        // 接受档
	Scope []recordWork // 历次工作对应的公司和门店
}

// recordWork 每段实际任职的范围均须有完整许可。
type recordWork struct {
	Job     int64  // 原工作
	Company string // 雇主
	Store   string // 实际门店
	Book    int64  // 原账套
}

// recordCheck 不跨事务复用。当前任务、凭据和原件均在授权后重验。
type recordCheck struct {
	*identityChange                       // 经原流程持久化的逐条归属变更
	card            *cardTransfer         // 经准确定位的唯一在用整卡
	swap            *cardSwap             // 合并后换过整卡时两边各自的去向
	works           []data.ProfileUse     // 双方当前在职工作及截止
	facts           *data.ResolutionFacts // 本次原始范围
	check           ResolutionReview      // 本次双方事实与审批依据
	plan            ResolutionPlan        // 后续落账只能使用实际核对的结论
}

// loadRecordPair 从原号重新发现双方，旧请求不能自行扩缩范围或添加影响项。
func (t *approvalTicket) loadRecordPair(q perstore.Lookup) (*termChange, error) {
	a := t.body.Term
	if a == nil || a.Axis != "RESOLUTION" || a.Resolution == nil || a.Value != "MERGE" && a.Value != "SPLIT" {
		return nil, ErrConflict
	}
	r := a.Resolution
	pair, err := t.resolveNumbers(q, r)
	if err != nil {
		return nil, err
	}
	f, err := data.LockResolutionPair(t.ctx, t.Tx, pair)
	if err != nil {
		return nil, err
	}
	// 仅固化方向和实际前件，逐项影响必须在本次重新生成。
	v := &termChange{approvalTicket: t, q: q}
	proof := &perstore.ResolutionProof{From: r.From, To: r.To, Prior: r.Prior, Proof: t.body.Key}
	c := &identityChange{termChange: v, r: proof, from: f.From, to: f.To}
	v.correction = c
	t.pair = &recordCheck{identityChange: c, facts: f}
	return v, t.pair.prepare(a.Value)
}

// resolveNumbers 永久号按企业查，未知档案与缺少办理权使用相同拒绝。
func (t *approvalTicket) resolveNumbers(q perstore.Lookup, r *perstore.ResolutionProof) (data.ResolutionPair, error) {
	pair := data.ResolutionPair{Tenant: q.Tenant, Kind: t.body.Term.Value}
	people, err := t.Tx.HcmPerPerson.Query().Where(p.TenantID(q.Tenant), p.PersonNoIn(r.From, r.To)).Select(p.FieldID, p.FieldPersonNo).All(t.ctx)
	if err != nil {
		return pair, err
	}
	// 锁定顺序与转出方向无关，按号重新确认两侧。
	for _, row := range people {
		if row.PersonNo == r.From {
			pair.From = row.ID
		}
		if row.PersonNo == r.To {
			pair.To = row.ID
		}
	}
	if len(people) != 2 || pair.From <= 0 || pair.To <= 0 || pair.From == pair.To {
		return pair, ErrForbidden
	}
	return pair, nil
}

// prepare 将原件的批准身份、公司、全部工作和清退依据一起绑定到修订摘要。
func (z *recordCheck) prepare(kind string) error {
	if err := z.indexScope(kind); err != nil {
		return err
	}
	if z.row == nil && !z.permit(z.me, "entry", "submit", "DRAFT") {
		return ErrForbidden
	}
	f := z.facts
	z.digest = orgDigest(f.From, f.To, f.Jobs, f.Segments, f.Bindings, f.Owners, f.Uses, f.Profiles, f.Retentions)
	// 旧流程只接受核准来源，此处使用锁内实际前件，仍共用回避、交接、清退和历史核验。
	for _, step := range []func() error{z.checkDirection, z.recordImpacts, z.identifiers, z.linkOriginal, z.bindingReview, z.validatePrior, z.loadSides} {
		if err := step(); err != nil {
			return err
		}
	}
	z.termChange.digest = orgDigest(z.digest, z.proof, z.body.Pair)
	return nil
}

// indexScope 以原归属档的真实主职定位申请门店，其他工作无论在职与否都纳入。
func (z *recordCheck) indexScope(kind string) error {
	f := z.facts
	basis := &recordBasis{From: f.From.ID, To: f.To.ID}
	jobs := map[int64]*ent.HcmPerEmployment{}
	for _, j := range f.Jobs {
		jobs[j.ID] = j
	}
	subject := z.recordSubject(kind)
	// 当前申请必须由实际门店办理，不能从无关门店选择另一条审批规则。
	for _, s := range f.Segments {
		j := jobs[s.EmploymentID]
		if j == nil {
			return ErrConflict
		}
		store := fmt.Sprint(s.OrgID)
		basis.Scope = append(basis.Scope, recordWork{j.ID, j.EmployerKey, store, s.OriginBookID})
		if s.Kind == "PRIMARY" && store == z.q.Store && j.PersonID == subject && s.OriginBookID == z.q.Book {
			z.job, z.segment = j, s
		}
	}
	return z.bindScope(basis, kind)
}

// recordSubject 拆回时原任职仍挂在被并档的一侧。
func (z *recordCheck) recordSubject(kind string) int64 {
	if kind == "SPLIT" {
		return z.to.ID
	}
	return z.from.ID
}

// bindScope 只在建单时初始化原单，后续复核发现任何范围变化均须重办。
func (z *recordCheck) bindScope(b *recordBasis, kind string) error {
	if z.job == nil {
		return ErrForbidden
	}
	if z.row != nil && orgDigest(z.body.Pair) != orgDigest(b) {
		return ErrConflict
	}
	z.body.Pair = b
	z.proof = perstore.TermProof{Resolution: z.r, Axis: "RESOLUTION", Book: fmt.Sprint(z.q.Book), Company: z.job.EmployerKey,
		Job: z.job.EmploymentNo, Store: z.q.Store, Day: z.q.Day.Format(time.DateOnly), Value: kind, Proof: z.body.Key, Service: "PER_RESOLUTION", Authority: "LOCAL", Owner: z.body.Owner}
	return nil
}

// recordImpacts 逐项关联原雇佣、任职、编制和下游交接，拆回严格采用原来的索引顺序。
func (z *recordCheck) recordImpacts() error {
	ids := map[int64]bool{}
	// 岗位与工作按原雇佣归属，不能用现根代替。
	for _, job := range z.facts.Jobs {
		if z.affects(job) {
			ids[job.ID] = true
			z.impact("EMPLOYMENT", fmt.Sprint(job.ID))
		}
	}
	var segments []int64
	for _, s := range z.facts.Segments {
		if ids[s.EmploymentID] {
			z.impact("SEGMENT", fmt.Sprint(s.ID))
			segments = append(segments, s.ID)
		}
	}
	// 下游接收方只核旧交接，工资考勤原账原样保留。
	if err := z.affectedSeats(segments); err != nil {
		return err
	}
	return z.priorHandoffs(z.facts.Jobs)
}

// loadSides 从真实号主和当地有效期间生成两份对照表；两份均须有明确工作。
func (z *recordCheck) loadSides() error {
	active, err := z.facts.ActiveWorks(z.ctx, z.Tx, z.Now)
	if err != nil {
		return err
	}
	z.works = active
	k := &z.check
	k.Kind, k.Tenant, k.Book, k.At = z.proof.Value, z.q.Tenant, z.q.Book, z.Now
	k.From = ResolutionFile{ID: z.from.ID, Key: z.from.PersonKey}
	k.To = ResolutionFile{ID: z.to.ID, Key: z.to.PersonKey}
	live, owners := activeJobs(active), workOwners(z.facts)
	// 岗位与工作按原雇佣归属，不能用现根代替。
	for _, job := range z.facts.Jobs {
		f := z.side(job.PersonID)
		j := ResolutionJob{ID: job.ID, Company: job.EmployerKey, Owner: owners[job.ID], Active: live[job.ID], From: job.ValidFrom.Format(time.DateOnly)}
		if job.ValidUntil != nil {
			j.Until = job.ValidUntil.Format(time.DateOnly)
		}
		f.Jobs = append(f.Jobs, j)
	}
	return z.checkSides()
}

// side 在 LockResolutionPair 已限定的事实内按真实原主分组。
func (z *recordCheck) side(id int64) *ResolutionFile {
	if id == z.from.ID {
		return &z.check.From
	}
	if id == z.to.ID {
		return &z.check.To
	}
	return nil
}

// checkSides 进入证件核对前先排除在办冲突、同公司双重在职和主号不清。
func (z *recordCheck) checkSides() error {
	k := &z.check
	var id int64
	if z.row != nil {
		id = z.row.CaseID
		k.History, k.Prior = z.rows(z.row.ID), z.prior
		if err := k.splitChanges(z.approvalTicket, z.facts); err != nil {
			return err
		}
	}
	// 不把当前申请自身算作冲突。
	k.detectConflict(id, z.facts)
	if k.clearance == changedPair || k.clearance == conflictingPair {
		return z.blockedBy(z.facts.BlockingRevision)
	}
	return z.assignOwners()
}

// assignOwners 互斥检查通过后再确认公司归属。
func (z *recordCheck) assignOwners() error {
	owners, state := z.check.owners()
	if state != "" {
		return ErrConflict
	}
	z.plan.CompanyOwners = owners
	return nil
}
