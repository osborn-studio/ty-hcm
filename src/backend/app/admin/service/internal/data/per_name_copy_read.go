// 同名独立副本只用于本次核对。原档用途失效后，副本不能延长可读期。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/per"
)

// nameReadClock 只在已核权的同名查阅事务内同时检查原档和副本，不改变清除计期。
type nameReadClock struct {
	RetentionRepo            // 原单和普通用途的计期器
	frame         *viewFrame // 经实时核权的本次查阅
	rows          viewRows   // 当前交付的副本和本人材料
	source        UseGuard   // 未改动的原档用途核查
}

// nameUseGuard 仅正式计期器需要识别跨主体副本。外接用途服务仍独立决定，拒绝时不能回退。
func (f *viewFrame) nameUseGuard(g UseGuard, rows viewRows) UseGuard {
	clock, ok := g.Clock.(RetentionRepo)
	if ok && f.grant.Route.Purpose == "NAME" {
		g.Clock = nameReadClock{clock, f, rows, g}
	}
	return g
}

// classify 本人原件按原单核期，候选副本须另有本核对行、独立归属及仍有效的原档用途。
func (c nameReadClock) classify(ctx context.Context, tx *ent.Tx, uses []*ent.HcmPerRetention, keys []PurgeUse) (map[PurgeUse]PurgeDecision, error) {
	fresh, copies := c.splitUses(uses)
	if len(copies) == 0 {
		return c.RetentionRepo.classify(ctx, tx, uses, keys)
	}
	if err := c.verifyCopies(ctx, tx, copies); err != nil {
		return nil, err
	}
	// 分类仅供本次读取。独立用途本身的封闭、撤用和最早截止仍由读取层逐份核实。
	out, err := c.freshDecisions(ctx, tx, fresh)
	if err != nil {
		return nil, err
	}
	for _, u := range copies {
		out[PurgeUse{u.TenantID, u.ID, u.Version}] = PurgeKeep
	}
	return out, nil
}

// splitUses 只将当前核对行的独立槽位交给副本检查。
func (c nameReadClock) splitUses(uses []*ent.HcmPerRetention) ([]*ent.HcmPerRetention, []*ent.HcmPerRetention) {
	var fresh, copies []*ent.HcmPerRetention
	for _, u := range uses {
		if copyTaskID(u.ScopeKey) == c.frame.grant.Route.Review {
			copies = append(copies, u)
		} else {
			fresh = append(fresh, u)
		}
	}
	return fresh, copies
}

// freshDecisions 本人所交材料继续走原单用途，不引用候选人的工作或时限。
func (c nameReadClock) freshDecisions(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerRetention) (map[PurgeUse]PurgeDecision, error) {
	if len(rows) == 0 {
		return map[PurgeUse]PurgeDecision{}, nil
	}
	keys, _ := purgeUses(rows)
	return c.RetentionRepo.classify(ctx, tx, rows, keys)
}

// verifyCopies 只认本次待核行的唯一人员和发起命令，不按用途名称直接放行。
func (c nameReadClock) verifyCopies(ctx context.Context, tx *ent.Tx, uses []*ent.HcmPerRetention) error {
	v := c.frame.grant.Route
	task, err := tx.HcmPerReview.Query().Where(r.TenantID(v.Tenant), r.ID(v.Review), r.BookID(v.Book), r.RevisionID(v.Revision), r.Generation(v.Generation), r.State("PENDING"), r.Kind("NAME")).Only(ctx)
	if err != nil || task.CandidateID == nil {
		return errSecret
	}
	doc, err := tx.HcmPerDocket.Query().Where(d.TenantID(v.Tenant), d.CaseID(v.Case), d.RevisionID(v.Revision), d.BookID(v.Book)).Only(ctx)
	if err != nil {
		return errSecret
	}
	// 已混用、别的命令生成或不属于本候选的副本均不能读取。
	copies, err := isolateNameCopies(ctx, tx, map[int64]*ent.HcmPerDocket{doc.CaseID: doc}, c.rows.secrets)
	if err != nil {
		return err
	}
	for _, u := range uses {
		if !copies[u.SecretID] || u.EmploymentID != nil || u.ProfileID != nil {
			return errSecret
		}
	}
	return c.checkOriginals(ctx, tx, *task.CandidateID)
}

// checkOriginals 与派发取同一份已办成档案。原件换版或缺页时不沿用旧副本。
func (c nameReadClock) checkOriginals(ctx context.Context, tx *ent.Tx, person int64) error {
	v := c.frame.grant.Route
	doc, err := tx.HcmPerDocket.Query().Where(d.TenantID(v.Tenant), d.PersonID(person), d.Kind("ENTRY"), d.Stage("APPLIED")).Order(ent.Desc(d.FieldRevisionID)).First(ctx)
	if err != nil || doc.CaseID == v.Case {
		return errSecret
	}
	set, err := DocketOriginals(doc)
	if err != nil {
		return err
	}
	// 仅读取当前原件元数据，不交付或解密原档。
	source, err := c.frame.lockFiles(ctx, set.Files)
	if err != nil {
		return err
	}
	source.uses, err = c.source.copyable(ctx, tx, source.links())
	if err != nil {
		return err
	}
	return c.checkPages(doc, set, source)
}

// checkPages 校验原件归属、完整槽位及有效用途，最早的截止同时约束交付和提交。
func (c nameReadClock) checkPages(doc *ent.HcmPerDocket, set per.OriginalSet, source viewRows) error {
	b := nameCopyBatch{assets: mapAssets(source.assets), secrets: mapSecrets(source.secrets), uses: source.uses}
	for _, file := range set.Files {
		if !b.validSource(doc, file) {
			return errSecret
		}
	}
	for _, u := range source.uses {
		if !copyUseMatches(doc, u) {
			return errSecret
		}
		c.frame.expire(u.UseUntil)
		c.frame.expire(u.DueAt)
	}
	// 本次可以只查看一页，但其序号、类别和原始归单时间必须与原档一致。
	return c.checkSlots(set.Files, b.assets)
}

// checkSlots 同时比对副本登记时保留的来源元数据。
func (c nameReadClock) checkSlots(files []per.Original, assets map[int64]*ent.HcmPerAsset) error {
	review := c.frame.grant.Route.Review
	targets := mapAssets(c.rows.assets)
	slots := map[string]*ent.HcmPerAsset{}
	for i, file := range files {
		slots[nameCopyScope(review, len(files), i)] = assets[file.ID]
	}
	// 本人新证不参与候选副本的逐页比对。
	for _, file := range c.frame.set.Files {
		if copyTaskID(file.Scope) != review {
			continue
		}
		a, b := slots[file.Scope], targets[file.ID]
		if a == nil || b == nil || a.Category != b.Category || a.Seq != b.Seq || a.SizeBytes != b.SizeBytes || !a.FirstAt.Equal(b.FirstAt) {
			return errSecret
		}
	}
	return nil
}
