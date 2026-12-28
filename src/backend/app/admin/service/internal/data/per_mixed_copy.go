// 混件切换要求业务方已核权，且所有仍需使用的份额都有可验读的独立副本。
package data

import (
	"context"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	m "go-wind-admin/app/admin/service/internal/data/ent/hcmperarchivemap"
	owner "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
)

// classifySource 已持有企业及原件锁，仅读当前副本，不反向申请业务锁。
func (p *purgeTxn) classifySource(ctx context.Context, rows []*ent.HcmPerRetention, uses []PurgeUse) (map[PurgeUse]PurgeDecision, error) {
	decisions, err := p.repo.Clock.Classify(ctx, p.Tx, uses)
	if err != nil || len(decisions) != len(rows) {
		return nil, errSecret
	}
	kept, changed := p.remaining(rows, decisions)
	if p.scope.Mixed && len(rows) > 1 && len(kept) == 0 {
		// 每份均已到期才没有待保全份额，未决和暂缓仍阻止封底。
		p.scope.Preserved = allExpired(decisions)
		if p.scope.Preserved && !p.hasOrigin(ctx, rows) {
			return nil, ErrPurgePending
		}
	}
	if !p.scope.Mixed || !changed || len(kept) == 0 {
		return decisions, nil
	}
	// 不信任外部保全标志，必须按真实独立副本逐份核对后才能撤用原件。
	p.scope.Preserved = p.preserved(ctx, kept)
	if !p.scope.Preserved {
		return decisions, nil
	}
	return expiredOriginals(kept, decisions), nil
}

// expiredOriginals 只撤原件用途，独立副本按自己的真实期限办理。
func expiredOriginals(kept []*ent.HcmPerRetention, decisions map[PurgeUse]PurgeDecision) map[PurgeUse]PurgeDecision {
	for _, v := range kept {
		decisions[PurgeUse{v.TenantID, v.ID, v.Version}] = PurgeExpired
	}
	return decisions
}

// hasOrigin 用途计期已逐行核过原单和工作，另核实际原件登记人的份额没有漏挂。
func (p *purgeTxn) hasOrigin(ctx context.Context, rows []*ent.HcmPerRetention) bool {
	r := p.row
	// 批次无逐件人员完整清单，不能从少数已到期行推断整批到期。
	if r.BatchID != nil || (r.CaseID == nil && r.PersonID == nil) {
		return false
	}
	// 只从与原案相符的用途提取主体。
	var subjects []string
	for _, row := range rows {
		if row.SubjectKey != nil && *row.SubjectKey != "" && (r.CaseID == nil || sameMixed(row.CaseID, r.CaseID)) {
			subjects = append(subjects, *row.SubjectKey)
		}
	}
	if len(subjects) == 0 {
		return false
	}
	if r.PersonID == nil {
		return true
	}
	// 指定了原案时，必须由同一份原案用途证明登记人。
	ok, err := p.HcmPerPerson.Query().Where(owner.TenantID(p.key.Tenant), owner.ID(*r.PersonID), owner.PersonKeyIn(subjects...)).Exist(ctx)
	return err == nil && ok
}

// allExpired 仅接受全部真实用途的明确到期结论。
func allExpired(decisions map[PurgeUse]PurgeDecision) bool {
	for _, d := range decisions {
		if d != PurgeExpired {
			return false
		}
	}
	return len(decisions) > 0
}

// remaining 发现多人混件时不能降级成同一人的多个用途。
func (p *purgeTxn) remaining(rows []*ent.HcmPerRetention, decisions map[PurgeUse]PurgeDecision) ([]*ent.HcmPerRetention, bool) {
	var kept []*ent.HcmPerRetention
	changed := false
	for _, v := range rows {
		if !sameMixed(v.SubjectKey, rows[0].SubjectKey) {
			p.scope.Mixed = true
		}
		// 未决用途不能由一份拆分映射直接消除。
		switch decisions[PurgeUse{v.TenantID, v.ID, v.Version}] {
		case PurgeKeep:
			kept = append(kept, v)
		case PurgeExpired:
			changed = true
		case PurgePending:
			p.scope.Preserved = false
		}
	}
	return kept, changed
}

// originalVersion 外删意图和回封都可能升版，只从同代首次封底事件核回源版本。
func (p *purgeTxn) originalVersion(ctx context.Context) int64 {
	if p.row.EraseEpoch == 0 {
		return p.row.Version
	}
	// 库内未发生外删时，封底事务只递增一次版本。
	if p.row.ObjectKey == nil && p.row.EraseState == "SEALED" {
		return p.row.Version - 1
	}
	if p.repo.Journal == nil {
		return 0
	}
	rows, err := readBatches(ctx, p.Tx, p.repo.Journal, PurgeReceipt{Key: p.key, Stage: "SEALED"})
	if err != nil || rows[0].Version > p.row.Version {
		return 0
	}
	return rows[0].Version - 1
}

// preserved 使用原件封闭前的版本和密文摘要定位拆件映射。
func (p *purgeTxn) preserved(ctx context.Context, kept []*ent.HcmPerRetention) bool {
	version := p.originalVersion(ctx)
	if version < 1 {
		return false
	}
	var fields []string
	for _, v := range kept {
		fields = append(fields, fmt.Sprintf("%s.%d", p.key.Item, v.ID))
	}
	maps, err := p.HcmPerArchiveMap.Query().Where(m.TenantID(p.key.Tenant), m.ObjectKind("MIXED"), m.RowID(p.key.ID), m.Edition(version),
		m.FieldCodeIn(fields...), m.OriginalDigest(p.row.Digest), m.State("MOVED"), m.ProofRefNEQ(""), m.SecretIDNotNil()).All(ctx)
	if err != nil || len(maps) != len(kept) {
		return false
	}
	// 每个接收方须有独立密文，不能仍指回原件或另一混件。
	var ids []int64
	for _, v := range maps {
		ids = append(ids, *v.SecretID)
	}
	return p.verifyCopies(ctx, ids, maps, kept)
}

// splitClaim 核准方须从凭证独立核对原用途、目标身份和密文摘要、授权与办理引用切换。
type splitClaim struct {
	Source  *ent.HcmPerSecret     // 原件及其锁内身份
	Use     *ent.HcmPerRetention  // 仍须保全的原用途
	Mapping *ent.HcmPerArchiveMap // 拆分凭证及原版
	Target  *ent.HcmPerSecret     // 实际目的记录
}

// verifyCopies 一次读取全部目标密文和用途，不为每个人单独发起查询。
func (p *purgeTxn) verifyCopies(ctx context.Context, ids []int64, maps []*ent.HcmPerArchiveMap, kept []*ent.HcmPerRetention) bool {
	copies, err := p.HcmPerSecret.Query().Where(s.TenantID(p.key.Tenant), s.IDIn(ids...), s.IDNEQ(p.key.ID), s.Item(p.key.Item), s.EraseState("OPEN"),
		s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).All(ctx)
	if err != nil || len(copies) != len(ids) || !p.independent(ctx, copies) {
		return false
	}
	// 逐件匹配同一拆分命令，禁止用其他命令的副本顶替。
	links := retentionIndex(maps, func(v *ent.HcmPerArchiveMap) int64 { return *v.SecretID })
	targets := make(map[string]int64, len(ids))
	originals := p.byField(kept)
	for _, copy := range copies {
		link := links[copy.ID]
		if link == nil || copy.CommandID == nil || *copy.CommandID != link.CommandID || !p.soundCopy(copy) {
			return false
		}
		// 映射仅有文本引用，无法替代独立核准或实际引用切换。
		old := originals[link.FieldCode]
		if old == nil || p.repo.verifySplit == nil || !p.repo.verifySplit(ctx, p.Tx, splitClaim{p.row, old, link, copy}) {
			return false
		}
		targets[link.FieldCode] = copy.ID
	}
	return p.copyUses(ctx, ids, targets, kept)
}

// byField 拆件的原用途采用同一原件下的字段与用途号定位。
func (p *purgeTxn) byField(kept []*ent.HcmPerRetention) map[string]*ent.HcmPerRetention {
	out := make(map[string]*ent.HcmPerRetention, len(kept))
	for _, v := range kept {
		out[fmt.Sprintf("%s.%d", p.key.Item, v.ID)] = v
	}
	return out
}

// soundCopy 只验读密文和绑定的不可变身份，不交付、记录或比较明文。
func (p *purgeTxn) soundCopy(copy *ent.HcmPerSecret) bool {
	body, err := p.repo.Store.Keys.verify(copy)
	defer clear(body)
	return err == nil && len(body) > 0 && copy.UID != p.row.UID && copy.Version > 0
}

// copyUses 目标必须是同一办理范围的单独、有效、未过期用途。
func (p *purgeTxn) copyUses(ctx context.Context, ids []int64, targets map[string]int64, kept []*ent.HcmPerRetention) bool {
	rows, err := p.HcmPerRetention.Query().Where(u.TenantID(p.key.Tenant), u.SecretIDIn(ids...)).All(ctx)
	if err != nil || len(rows) != len(kept) {
		return false
	}
	keys, _ := purgeUses(rows)
	results, err := p.repo.Clock.Classify(ctx, p.Tx, keys)
	if err != nil || len(results) != len(keys) {
		return false
	}
	index := retentionIndex(rows, func(v *ent.HcmPerRetention) int64 { return v.SecretID })
	// 以原用途编号对应拆件，不能凭同名或同一公司换人。
	for _, old := range kept {
		v := index[targets[fmt.Sprintf("%s.%d", p.key.Item, old.ID)]]
		if !sameUse(old, v) || results[PurgeUse{v.TenantID, v.ID, v.Version}] != PurgeKeep {
			return false
		}
	}
	return true
}

// sameUse 拆分不能变更所属账套、人员、原事、授权边界或到期日。
func sameUse(old, v *ent.HcmPerRetention) bool {
	return v != nil && v.State == "OPEN" && v.ClosedAt == nil && usable(v) && !v.FromAt.Before(old.FromAt) &&
		v.BookID == old.BookID && v.ScopeKey == old.ScopeKey && sameMixed(v.SubjectKey, old.SubjectKey) && sameMixed(v.CompanyKey, old.CompanyKey) &&
		sameMixed(v.CaseID, old.CaseID) && sameMixed(v.EmploymentID, old.EmploymentID) && sameMixed(v.ProfileID, old.ProfileID) &&
		sameMixedTime(v.UseUntil, old.UseUntil) && sameMixedTime(v.DueAt, old.DueAt)
}

// sameMixed 可空业务定位必须同时缺席或值完全相等。
func sameMixed[T comparable](a, b *T) bool { return a == b || a != nil && b != nil && *a == *b }

// sameMixedTime 不把时区表示的差异误判为不同期限。
func sameMixedTime(a, b *time.Time) bool { return a == b || a != nil && b != nil && a.Equal(*b) }

// independent 用正常读链的批量归类确认目标未再次混装。
func (p *purgeTxn) independent(ctx context.Context, copies []*ent.HcmPerSecret) bool {
	g := p.repo.Store.Uses
	if g.Scopes == nil {
		return false
	}
	links := make([]SecretLink, len(copies))
	for i, v := range copies {
		links[i] = reference(v).Freeze()
	}
	scopes, err := g.Scopes(ctx, p.Tx, links)
	if err != nil || len(scopes) != len(links) {
		return false
	}
	// 证卡照片还须有同版归档分类。
	for _, link := range links {
		if scopes[link].Mixed || !scopes[link].Covers(link.Item) {
			return false
		}
	}
	return true
}
