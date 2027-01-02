// 清单只需知道恢复范围有没有变，按同一快照成批取数，不加锁，也不作办理依据。
package perstore

import (
	"context"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	j "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	n "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	k "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/flow"
)

// ExitRecoveryItem 一张关联单要核的范围，挑选规则和单件办理共用。
type ExitRecoveryItem struct {
	Owner  *ent.HcmPerDocket // 关联单登记。
	Facts  *ExitRecovery     // 传入核查起点，取数后为当前范围。
	Err    error             // 本单范围冲突，不影响同页其他单据。
	people map[int64]bool    // 本人及被合并的原档案。
}

// ExitRecoveryPage 同一企业、同一时刻的一批关联单。
type ExitRecoveryPage struct {
	Tenant   int64                       // 当前企业。
	At       time.Time                   // 读取清单的时刻。
	Items    []*ExitRecoveryItem         // 需要核范围的单据。
	people   []int64                     // 全部相关档案。
	jobs     []*ent.HcmPerEmployment     // 全部相关工作。
	segments []*ent.HcmPerSegment        // 全部现行工作段。
	profiles []*ent.HcmPerProfile        // 全部现行资料版。
	states   map[int64]*ent.HcmPerSecret // 资料引用的密文状态。
}

// Load 每类资料只查一次，再分给各单据，不在循环里查库。
func (g *ExitRecoveryPage) Load(ctx context.Context, tx *ent.Tx) error {
	if len(g.Items) == 0 {
		return nil
	}
	for _, read := range []func(context.Context, *ent.Tx) error{g.loadPeople, g.loadWork, g.loadProfiles} {
		if err := read(ctx, tx); err != nil {
			return err
		}
	}
	for _, v := range g.Items {
		v.Err = g.assign(v)
	}
	return nil
}

// loadPeople 先按档案号或登记键找到本人，再补上同一根下被合并的档案。
func (g *ExitRecoveryPage) loadPeople(ctx context.Context, tx *ent.Tx) error {
	var ids []int64
	var keys []string
	for _, v := range g.Items {
		ids, keys = append(ids, idOf(v.Owner.PersonID)...), append(keys, v.Owner.SubjectKey)
	}
	found, err := tx.HcmPerPerson.Query().Where(n.TenantID(g.Tenant), n.Or(n.IDIn(ids...), n.PersonKeyIn(keys...))).All(ctx)
	if err != nil {
		return err
	}
	// 已合并的档案从现行档案找起。
	roots := make([]int64, 0, len(found))
	for _, row := range found {
		roots = append(roots, personRoot(row))
	}
	return g.loadFamily(ctx, tx, found, roots)
}

// loadFamily 同一根下的旧档案也可能挂着工作和资料，要一起收。
func (g *ExitRecoveryPage) loadFamily(ctx context.Context, tx *ent.Tx, found []*ent.HcmPerPerson, roots []int64) error {
	rows, err := tx.HcmPerPerson.Query().Where(n.TenantID(g.Tenant), n.Or(n.IDIn(roots...), n.CanonicalIDIn(roots...))).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		g.people = append(g.people, row.ID)
	}
	for _, v := range g.Items {
		v.join(found, rows)
	}
	return nil
}

// personRoot 已合并的档案归到现行档案，其余就是自己。
func personRoot(row *ent.HcmPerPerson) int64 {
	if row.CanonicalID != nil {
		return *row.CanonicalID
	}
	return row.ID
}

// join 只收本单当事人自己的档案，同页其他人不能混入。
func (v *ExitRecoveryItem) join(found, rows []*ent.HcmPerPerson) {
	roots := map[int64]bool{}
	for _, row := range found {
		if row.PersonKey == v.Owner.SubjectKey || v.Owner.PersonID != nil && row.ID == *v.Owner.PersonID {
			roots[personRoot(row)] = true
		}
	}
	v.people = map[int64]bool{}
	for _, row := range rows {
		if roots[row.ID] || row.CanonicalID != nil && roots[*row.CanonicalID] {
			v.people[row.ID] = true
		}
	}
}

// loadWork 工作和现行工作段按编号排序，和单件办理的先后一致。
func (g *ExitRecoveryPage) loadWork(ctx context.Context, tx *ent.Tx) error {
	var err error
	g.jobs, err = tx.HcmPerEmployment.Query().Where(j.TenantID(g.Tenant), j.PersonIDIn(g.people...)).Order(ent.Asc(j.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	ids := make([]int64, 0, len(g.jobs))
	for _, row := range g.jobs {
		ids = append(ids, row.ID)
	}
	g.segments, err = tx.HcmPerSegment.Query().Where(s.TenantID(g.Tenant), s.EmploymentIDIn(ids...), s.ReplacedByIsNil()).Order(ent.Asc(s.FieldID)).All(ctx)
	return err
}

// loadProfiles 只取现行资料版和密文的清除状态，不读明文。
func (g *ExitRecoveryPage) loadProfiles(ctx context.Context, tx *ent.Tx) error {
	var err error
	g.profiles, err = tx.HcmPerProfile.Query().Where(p.TenantID(g.Tenant), p.PersonIDIn(g.people...), p.ActiveFromLTE(g.At),
		p.Or(p.ActiveUntilIsNil(), p.ActiveUntilGT(g.At))).Order(ent.Asc(p.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	var ids []int64
	for _, row := range g.profiles {
		ids = append(ids, idOf(row.SecretID)...)
	}
	// 清除状态按密文编号对应，缺失时由挑选规则判为冲突。
	rows, err := tx.HcmPerSecret.Query().Where(k.TenantID(g.Tenant), k.IDIn(ids...)).Select(k.FieldID, k.FieldEraseState, k.FieldPurgedAt).All(ctx)
	g.states = recoveryStates(rows)
	return err
}

// assign 按单件办理的规则挑出本单范围，只补历史的更正不核现行资料。
func (g *ExitRecoveryPage) assign(v *ExitRecoveryItem) error {
	r, o := v.Facts, v.Owner
	if len(v.people) == 0 || o.EmploymentID == nil {
		return flow.ErrConflict
	}
	if err := g.assignWork(v); err != nil || r.HistoryOnly {
		return err
	}
	return g.assignProfiles(v)
}

// assignProfiles 收本人现行资料，再按清除状态挑出还能沿用的。
func (g *ExitRecoveryPage) assignProfiles(v *ExitRecoveryItem) error {
	r := v.Facts
	r.Profiles = []*ent.HcmPerProfile{}
	for _, row := range g.profiles {
		if v.people[row.PersonID] {
			r.Profiles = append(r.Profiles, row)
		}
	}
	ids, err := r.secretIDs()
	if err != nil {
		return err
	}
	// 缺任何一份密文状态都不能判断能否沿用。
	for _, id := range ids {
		if g.states[id] == nil {
			return flow.ErrConflict
		}
	}
	return r.filterProfiles(g.states)
}

// assignWork 本单工作必收，其他工作只收原失效日之后仍有效的。
func (g *ExitRecoveryPage) assignWork(v *ExitRecoveryItem) error {
	r, jobs := v.Facts, []*ent.HcmPerEmployment{}
	for _, row := range g.jobs {
		if v.people[row.PersonID] && (row.ID == *v.Owner.EmploymentID || row.ValidUntil == nil || row.ValidUntil.After(r.From)) {
			jobs = append(jobs, row)
		}
	}
	ids, err := r.takeJobs(v.Owner, jobs)
	if err != nil {
		return err
	}
	// 工作段含原失效日当天结束的，和单件办理的边界一致。
	r.Segments = []*ent.HcmPerSegment{}
	for _, row := range g.segments {
		if slices.Contains(ids, row.EmploymentID) && (row.ValidUntil == nil || !row.ValidUntil.Before(r.From)) {
			r.Segments = append(r.Segments, row)
		}
	}
	return nil
}
