// 现行跟进逐日核对，只承认同一版投递、交接及相应结清凭据。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperhandoff"
	h "go-wind-admin/app/admin/service/internal/data/ent/hcmperhold"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// retentionHolds 所有回执均以真实跟进编号索引，不能用日期或月份顶替。
type retentionHolds struct {
	manual     map[int64]bool                // 已核实本版人工办结依据
	open       map[int64]map[int64]bool      // 每份用途当前挂起的明细
	items      []*ent.HcmPerFollowup         // 本批工作、报到及原单的相关明细
	pending    map[int64]bool                // 尚无答复的更正
	deliveries map[int64]*ent.HcmPerDelivery // 原投递
	handoffs   map[int64]*ent.HcmPerHandoff  // 工作逐日交接
}

// loadHolds 同批查询所有用途及原事项，覆盖漏挂暂缓及前版未决。
func (f *retentionBatch) loadHolds(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerRetention) error {
	var ids []int64
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	cases, jobs, episodes := f.origins()
	// 先核本份关联，再取同次报到及同工作的完整更正链。
	holds, err := tx.HcmPerHold.Query().Where(h.TenantID(f.tenant), h.RetentionIDIn(ids...), h.EndedAtIsNil()).All(ctx)
	if err != nil {
		return err
	}
	held := f.indexHolds(holds)
	f.items, err = tx.HcmPerFollowup.Query().Where(i.TenantID(f.tenant), i.Or(i.IDIn(held...), i.CaseIDIn(cases...), i.EmploymentIDIn(jobs...), i.EpisodeKeyIn(episodes...))).All(ctx)
	if err != nil || len(f.items) == 0 {
		return err
	}
	return f.receipts(ctx, tx)
}

// origins 沿原单、工作和同次报到收集关联键。
func (f *retentionBatch) origins() ([]int64, []int64, []string) {
	var cases, jobs []int64
	for id := range f.cases {
		cases = append(cases, id)
	}
	var episodes []string
	for id, job := range f.jobs {
		jobs = append(jobs, id)
		if job.EpisodeKey != nil {
			episodes = append(episodes, *job.EpisodeKey)
		}
	}
	return cases, jobs, episodes
}

// indexHolds 不把一个工作的争议扩展到同人另一工作。
func (f *retentionBatch) indexHolds(rows []*ent.HcmPerHold) []int64 {
	f.open = make(map[int64]map[int64]bool)
	var ids []int64
	for _, v := range rows {
		if f.open[v.RetentionID] == nil {
			f.open[v.RetentionID] = make(map[int64]bool)
		}
		f.open[v.RetentionID][v.FollowupID] = true
		ids = append(ids, v.FollowupID)
	}
	return ids
}

// receipts 工作交接与投递分开查询，避免同日多次更正的回执混用。
func (f *retentionBatch) receipts(ctx context.Context, tx *ent.Tx) error {
	var ids []int64
	for _, v := range f.items {
		ids = append(ids, v.ID)
	}
	delivered, err := tx.HcmPerDelivery.Query().Where(d.TenantID(f.tenant), d.FollowupIDIn(ids...)).All(ctx)
	if err != nil {
		return err
	}
	f.deliveries = retentionIndex(delivered, func(v *ent.HcmPerDelivery) int64 { return *v.FollowupID })
	// 交接和待核更正按同一批真实明细查询。
	handoffs, err := tx.HcmPerHandoff.Query().Where(a.TenantID(f.tenant), a.FollowupIDIn(ids...)).All(ctx)
	if err != nil {
		return err
	}
	f.handoffs = retentionIndex(handoffs, func(v *ent.HcmPerHandoff) int64 { return *v.FollowupID })
	return f.changes(ctx, tx, ids)
}

// changes 批量加载更正、责任登记和人工核结，分别核对。
func (f *retentionBatch) changes(ctx context.Context, tx *ent.Tx, ids []int64) error {
	proofs, err := tx.HcmPerEvidence.Query().Where(e.TenantID(f.tenant), e.FollowupIDIn(ids...), e.Or(e.ProofKindIn("PENDING_CHANGE", "REGISTER", "MANUAL_CHECK"), e.ReplyToNotNil())).
		Order(ent.Asc(e.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	f.pending = unansweredRetention(proofs)
	f.checkVersions()
	return f.manualClosures(ctx, tx, proofs)
}

// unansweredRetention 只接受同账、同一版、同一更正凭据的明确回复。
func unansweredRetention(rows []*ent.HcmPerEvidence) map[int64]bool {
	replies := make(map[int64]*ent.HcmPerEvidence)
	for _, v := range rows {
		if v.ReplyTo != nil && v.ProofKind != nil && *v.ProofKind == "CHANGE_REPLY" {
			replies[*v.ReplyTo] = v
		}
	}
	pending := make(map[int64]bool)
	// 旧版仍有未核时不能只取最新一行的状态。
	for _, v := range rows {
		if v.ProofKind == nil || *v.ProofKind != "PENDING_CHANGE" {
			continue
		}
		reply := replies[v.ID]
		if reply == nil || reply.BookID != v.BookID || reply.Edition != v.Edition || *reply.FollowupID != *v.FollowupID ||
			v.ProofKey == nil || reply.ProofKey == nil || *v.ProofKey != *reply.ProofKey {
			pending[*v.FollowupID] = true
		}
	}
	return pending
}

// checked 已到期且存在暂缓的原文在普通读链一律拒绝。
func (f *retentionBatch) checked(v *ent.HcmPerRetention) PurgeDecision {
	result := f.decide(v)
	if result == PurgeExpired && (len(f.open[v.ID]) != 0 || !f.cleared(v)) {
		return PurgePending
	}
	return result
}

// belongs 同一工作或由同次报到接续，按原单独立核对未入职事项。
func (f *retentionBatch) belongs(v *ent.HcmPerRetention, item *ent.HcmPerFollowup) bool {
	var doc *ent.HcmPerDocket
	if v.CaseID != nil {
		doc = f.dockets[*v.CaseID]
	}
	job := f.jobs[workID(v, doc)]
	if job == nil {
		return v.CaseID != nil && item.CaseID == *v.CaseID
	}
	return item.EmploymentID != nil && *item.EmploymentID == job.ID || job.EpisodeKey != nil && item.EpisodeKey == *job.EpisodeKey
}

// cleared 未结、未核、期间错配、仅受理及迟到旧回执均不代表当前版结清。
func (f *retentionBatch) cleared(v *ent.HcmPerRetention) bool {
	for _, item := range f.items {
		if !f.belongs(v, item) {
			continue
		}
		if f.pending[item.ID] || item.CompanyKey != *v.CompanyKey || item.SubjectKey != *v.SubjectKey {
			return false
		}
		// 已结束现行性的旧版不代表新结论。
		if item.SupersededAt != nil {
			continue
		}
		if item.Status != "CLOSED" || item.ClosedAt == nil || item.ClosedAt.After(f.at) || !f.received(item) {
			return false
		}
	}
	return true
}

// received 人工事项无外部投递，有工作时必须另核同版交接。
func (f *retentionBatch) received(v *ent.HcmPerFollowup) bool {
	delivery, exists := f.deliveries[v.ID]
	handoff, linked := f.handoffs[v.ID]
	if v.Routing == "MANUAL" {
		return f.manualReceived(v, exists, linked)
	}
	_, key, err := perstore.FollowupKeys(v.ID)
	if err != nil || delivery == nil || delivery.BookID != v.BookID || delivery.State != "SUCCESS" || delivery.Kind != "HANDOFF" ||
		delivery.ReceiptKey == nil || delivery.ReceiptRef == nil || delivery.InstructionKey != key {
		return false
	}
	if v.Routing == "ARRIVAL" {
		return !linked && v.HandoffID == nil && v.ArrivalID != nil && v.EmploymentID == nil
	}
	return dailyReceipt(v, handoff, delivery)
}

// manualReceived 人工核结不能替代已有投递或交接。
func (f *retentionBatch) manualReceived(v *ent.HcmPerFollowup, exists, linked bool) bool {
	return !exists && !linked && v.HandoffID == nil && f.manual[v.ID]
}

// dailyReceipt 日键取本版实际覆盖日，不以同月的其他交接代替。
func dailyReceipt(v *ent.HcmPerFollowup, handoff *ent.HcmPerHandoff, delivery *ent.HcmPerDelivery) bool {
	period := followupPeriod(v)
	if v.Routing != "WORK" || handoff == nil || handoff.FormatCode != "PER_DAY" || handoff.BookID != v.BookID {
		return false
	}
	return v.HandoffID != nil && handoff.ID == *v.HandoffID && handoff.State == "CONFIRMED" && handoff.ReceiptRef != nil &&
		*handoff.ReceiptRef == *delivery.ReceiptRef && handoff.InstructionKey == delivery.InstructionKey && handoff.RevisionID == v.RevisionID && dailyOrigin(v, handoff, period)
}

// dailyOrigin 来源必须对应同一日及同一工作。
func dailyOrigin(v *ent.HcmPerFollowup, handoff *ent.HcmPerHandoff, period string) bool {
	source, _, err := perstore.FollowupKeys(v.ID)
	return err == nil && handoff.SourceItem == source && handoff.PeriodKey == period && v.EmploymentID != nil &&
		handoff.EmploymentID != nil && *handoff.EmploymentID == *v.EmploymentID
}

// checkVersions 只有同一日、同一事项的有效接续才能替代旧版，断链或多条后继均待核。
func (f *retentionBatch) checkVersions() {
	index := retentionIndex(f.items, func(v *ent.HcmPerFollowup) int64 { return v.ID })
	successors := make(map[int64]int)
	for _, v := range f.items {
		prior := index[followupID(v.PriorID)]
		if !retentionSuccessor(prior, v) {
			f.pending[v.ID] = true
			continue
		}
		if prior != nil {
			successors[prior.ID]++
		}
	}
	// 前件失去现行性，必须能在同一批事实中找到唯一后件。
	for _, v := range f.items {
		if v.SupersededAt != nil && successors[v.ID] != 1 {
			f.pending[v.ID] = true
		}
	}
}

// retentionSuccessor 沿用逐日交接的版本规则，另核对办理归属与来源日。
func retentionSuccessor(old, next *ent.HcmPerFollowup) bool {
	if next.PriorID == nil {
		return followsVersion(nil, next)
	}
	return old != nil && followsVersion([]*ent.HcmPerFollowup{old}, next) &&
		old.BookID == next.BookID && old.SubjectKey == next.SubjectKey && old.CompanyKey == next.CompanyKey &&
		old.EpisodeKey == next.EpisodeKey && old.OriginLineKey == next.OriginLineKey && old.Kind == next.Kind &&
		followupPeriod(old) == followupPeriod(next)
}
