// 原命令回查后按整批核对主库分人行、子命令及原修订。缺证时只能继续核查。
package perstore

import (
	"context"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	cmd "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	group "go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	line "go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	item "go-wind-admin/app/admin/service/internal/data/ent/hcmperitem"
	reg "go-wind-admin/app/admin/service/internal/data/ent/hcmperregistration"
	review "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	rev "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ImportLedger 同一事务的只读索引，不把上传内容或客户端回执当成落库证据。
type ImportLedger struct {
	groups        map[int64]*ent.HcmPerGroup        // 真实受理账套组
	items         map[int64]*ent.HcmPerItem         // 原批物理行
	rows          map[int64][]*ent.HcmPerImportLine // 每组的全部业务行
	counts        map[string]int                    // 企业内每次尝试的全部明细数，包含错挂其他组的行
	commands      map[int64]*ent.HcmCommand         // 各账套子命令
	seen          map[string]bool                   // 原尝试是否已有命令或其他组的行
	revisions     map[int64]*ent.HcmRevision        // 各业务账套原修订
	registrations map[int64]*ent.HcmPerRegistration // 已核原登记
	reviews       map[int64]*ent.HcmPerReview       // 启用组的独立核对
	prior         map[int64]*ent.HcmPerImportLine   // 退回后逐行关联的前件
}

// LoadImportLedger 由持锁调用方一次传入本批待查组，不能传空条件或跨企业查。
func LoadImportLedger(ctx context.Context, db *ent.Client, refs []ImportRef) (ImportLedger, error) {
	if db == nil || len(refs) == 0 || len(refs) > perfile.MaxRows || refs[0].Tenant <= 0 {
		return ImportLedger{}, roles.ErrInvalid
	}
	ids, keys := make([]int64, len(refs)), make([]string, len(refs))
	for i, r := range refs {
		if r.Tenant != refs[0].Tenant || r.Batch != refs[0].Batch || r.Book != refs[0].Book || r.Group <= 0 || r.Attempt == "" {
			return ImportLedger{}, roles.ErrConflict
		}
		ids[i], keys[i] = r.Group, r.Attempt
	}
	// 在同一主库视图中批量加载全部人组的原始证据。
	src := ledgerQuery{ctx: ctx, db: db, tenant: refs[0].Tenant, ids: ids, keys: keys}
	var l ImportLedger
	if err := src.sources(&l); err != nil {
		return ImportLedger{}, err
	}
	return l, nil
}

// ledgerQuery 查询键全部取原人组，不在循环内访问数据库。
type ledgerQuery struct {
	ctx    context.Context // 同一回查上下文
	db     *ent.Client     // 原事务客户端
	tenant int64           // 原企业
	ids    []int64         // 已选人组
	keys   []string        // 原尝试
}

// sources 组和原文件行均按当前企业限定，不依赖数据库默认查询范围。
func (q ledgerQuery) sources(l *ImportLedger) error {
	gs, e := q.db.HcmPerGroup.Query().Where(group.TenantID(q.tenant), group.IDIn(q.ids...)).All(q.ctx)
	if e != nil {
		return e
	}
	l.groups = make(map[int64]*ent.HcmPerGroup, len(gs))
	for _, g := range gs {
		l.groups[g.ID] = g
	}
	// 文件项按组批量取回，随后通过物理行号核对来源。
	is, e := q.db.HcmPerItem.Query().Where(item.TenantID(q.tenant), item.GroupIDIn(q.ids...)).All(q.ctx)
	if e != nil {
		return e
	}
	l.items = make(map[int64]*ent.HcmPerItem, len(is))
	for _, i := range is {
		l.items[i.ID] = i
	}
	return q.attempts(l)
}

// attempts 原组与原尝试取并集，不能漏掉错误关联的行。
func (q ledgerQuery) attempts(l *ImportLedger) error {
	rows, e := q.db.HcmPerImportLine.Query().Where(line.TenantID(q.tenant), line.Or(line.GroupIDIn(q.ids...), line.AttemptKeyIn(q.keys...))).All(q.ctx)
	if e != nil {
		return e
	}
	return q.indexRows(l, rows)
}

// indexRows 先归组再收集外键，空外键不能产生真实命中。
func (q ledgerQuery) indexRows(l *ImportLedger, rows []*ent.HcmPerImportLine) error {
	l.rows = map[int64][]*ent.HcmPerImportLine{}
	l.counts = map[string]int{}
	l.seen = map[string]bool{}
	var revisions, regs, reviews, prior []int64
	for _, v := range rows {
		l.rows[v.GroupID] = append(l.rows[v.GroupID], v)
		l.counts[v.AttemptKey]++
		if v.CommandID != nil || v.RevisionID != nil || v.CaseID != nil || v.ReviewID != nil {
			l.seen[v.AttemptKey] = true
		}
		// 收集本轮实际引用的编号，再按引用类别分别批量读取。
		revisions = append(revisions, importID(v.RevisionID))
		regs = append(regs, importID(v.RegistrationID))
		reviews = append(reviews, importID(v.ReviewID))
		prior = append(prior, importID(v.PriorID))
	}
	if e := q.dependencies(l, regs, reviews, prior); e != nil {
		return e
	}
	return q.mirrors(l, revisions)
}

// importID 选查前未生成的编号使用零，不能匹配已有业务记录。
func importID(id *int64) int64 {
	if id == nil {
		return 0
	}
	return *id
}

// dependencies 新人只用登记号，在职名单只用原工号及独立核对。
func (q ledgerQuery) dependencies(l *ImportLedger, regs, reviews, prior []int64) error {
	rs, e := q.db.HcmPerRegistration.Query().Where(reg.TenantID(q.tenant), reg.IDIn(regs...)).All(q.ctx)
	if e != nil {
		return e
	}
	l.registrations = map[int64]*ent.HcmPerRegistration{}
	for _, v := range rs {
		l.registrations[v.ID] = v
	}
	// 核对记录与登记号分开加载，避免两类行号互借。
	checks, e := q.db.HcmPerReview.Query().Where(review.TenantID(q.tenant), review.IDIn(reviews...)).All(q.ctx)
	if e != nil {
		return e
	}
	l.reviews = map[int64]*ent.HcmPerReview{}
	for _, v := range checks {
		l.reviews[v.ID] = v
	}
	return q.previous(l, prior)
}

// previous 原组退回后不允许新尝试串到无关人的行。
func (q ledgerQuery) previous(l *ImportLedger, prior []int64) error {
	ps, e := q.db.HcmPerImportLine.Query().Where(line.TenantID(q.tenant), line.IDIn(prior...)).All(q.ctx)
	if e != nil {
		return e
	}
	l.prior = map[int64]*ent.HcmPerImportLine{}
	for _, v := range ps {
		l.prior[v.ID] = v
	}
	return nil
}

// mirrors 只取原修订标识与归属，不读取草稿内容或当下可变的审批状态。
func (q ledgerQuery) mirrors(l *ImportLedger, ids []int64) error {
	cs, e := q.db.HcmCommand.Query().Where(cmd.TenantID(q.tenant), cmd.RequestKeyIn(q.keys...), cmd.ActionCodeHasPrefix("PER_")).All(q.ctx)
	if e != nil {
		return e
	}
	l.commands = map[int64]*ent.HcmCommand{}
	for _, v := range cs {
		l.commands[v.ID] = v
		l.seen[v.RequestKey] = true
	}
	// 禁止批量读取修订正文。
	rs, e := q.db.HcmRevision.Query().Where(rev.TenantID(q.tenant), rev.IDIn(ids...)).Select(rev.FieldID, rev.FieldCaseID, rev.FieldBookID).All(q.ctx)
	if e != nil {
		return e
	}
	l.revisions = map[int64]*ent.HcmRevision{}
	for _, v := range rs {
		l.revisions[v.ID] = v
	}
	return nil
}

// Confirms 独立查过原命令才能传入未收结论。组有任何已收证据时不许续办。
func (l ImportLedger) Confirms(a ImportAttempt, r ImportReceipt) bool {
	k := a.Ref
	g := l.groups[k.Group]
	if !a.valid() || k != r.Ref || !k.matchesGroup(g) {
		return false
	}
	rows := l.rows[k.Group]
	// 每条组内明细另核尝试键，两边同时相等才能排除同键错挂。
	if len(rows) != len(a.Items) || l.counts[k.Attempt] != len(rows) {
		return false
	}
	// 已核未收也须逐行核实，发现任何真实命令或原单均停止续办。
	if r.State == "VERIFIED_EMPTY" {
		return r.Case == 0 && r.Revision == 0 && len(r.Lines) == 0 && !l.seen[k.Attempt] &&
			g.State == "SELECTED" && g.CaseID == nil && g.RevisionID == nil && l.matchesLines(a, r, rows)
	}
	if a.Match(r) != nil || !r.matchesGroupResult(g) {
		return false
	}
	return l.matchesLines(a, r, rows)
}

// matchesGroupResult 本账套的受理状态、原单和修订须同时与组回执相同。
func (r ImportReceipt) matchesGroupResult(g *ent.HcmPerGroup) bool {
	return g.State == r.State && importID(g.CaseID) == r.Case && importID(g.RevisionID) == r.Revision
}

// matchesGroup 原尝试不得借用其他业务账套、批次或人组的受理结果。
func (k ImportRef) matchesGroup(g *ent.HcmPerGroup) bool {
	return g != nil && g.TenantID == k.Tenant && g.BookID == k.Book && g.BatchID == k.Batch && g.GroupKey == k.Key && g.Digest == k.Digest
}

// matchesLines 以原物理行重新定位原件、登记和前件，顺序无关。
func (l ImportLedger) matchesLines(a ImportAttempt, r ImportReceipt, rows []*ent.HcmPerImportLine) bool {
	links := r.byItem()
	originals := make([]perfile.ImportOriginal, 0, len(rows))
	routes := map[int]ImportRoute{}
	for _, v := range a.Unit.Lines {
		routes[v.Row] = v
	}
	// 核验一行即移除，防止相同的原行被重复引用。
	for _, v := range rows {
		n := int(v.RowNo)
		route, ok := routes[n]
		if !ok || a.Items[n] != v.ItemID || !l.original(a, v, route) {
			return false
		}
		if r.State == "VERIFIED_EMPTY" && v.State != "SELECTED" || r.State != "VERIFIED_EMPTY" && !l.mirror(v, links[v.ItemID].Mirror) {
			return false
		}
		originals = append(originals, l.frozen(v))
		delete(routes, n)
	}
	return len(routes) == 0 && perfile.ImportDigest(a.Ref.Key, originals) == a.Ref.Digest
}

// frozen 仅在原件与登记归属已核实后调用，复算时不信任回执提供的姓名或业务号。
func (l ImportLedger) frozen(v *ent.HcmPerImportLine) perfile.ImportOriginal {
	f := perfile.ImportIdentity{Subject: v.SubjectKey, Company: v.CompanyKey, Book: v.BookID}
	// 名单使用公司原号，新人使用企业登记号，禁止两种编号互换。
	if v.StaffNo != nil {
		f.StaffNo = *v.StaffNo
	} else {
		f.RegKey = l.registrations[importID(v.RegistrationID)].RegKey
	}
	return perfile.ImportOriginal{Digest: l.items[v.ItemID].Digest, Identity: f}
}

// byItem Match 已经排除重复行，按原文件项查找，不依赖回执顺序。
func (r ImportReceipt) byItem() map[int64]ImportLink {
	links := map[int64]ImportLink{}
	for _, v := range r.Lines {
		links[v.Item] = v
	}
	return links
}

// original 同一尝试的原批、原件和退回前件都要符合实际来源。
func (l ImportLedger) original(a ImportAttempt, v *ent.HcmPerImportLine, route ImportRoute) bool {
	if !l.matchesItem(a.Ref, v, route) {
		return false
	}
	if v.SubjectKey == "" || v.CompanyKey == "" || route.Prior != importID(v.PriorID) || !l.origin(v, route.Origin, a.Unit.Hire) {
		return false
	}
	// 同号已收或关联到正本时，即使单号丢失也必须先追查原登记。
	if a.Unit.Hire && v.CaseID == nil {
		r := l.registrations[importID(v.RegistrationID)]
		if r.State != "VERIFIED" || r.AliasID != nil {
			return false
		}
	}
	return l.matchesPrior(a, v, route)
}

// matchesItem 同时核原件的物理位置、来源键和受理批次。
func (l ImportLedger) matchesItem(k ImportRef, v *ent.HcmPerImportLine, route ImportRoute) bool {
	i := l.items[v.ItemID]
	return i != nil && batchDigest.MatchString(i.Digest) && i.GroupID == k.Group && i.BookID == k.Book && i.RowNo == v.RowNo && v.BatchID == k.Batch &&
		v.SourceBookID == k.Book && v.BookID == route.Book && v.AttemptKey == k.Attempt && i.SourceKey == route.Origin
}

// matchesPrior 修正行只准接续同一人在同一公司的原尝试，不能改写已采用行。
func (l ImportLedger) matchesPrior(a ImportAttempt, v *ent.HcmPerImportLine, route ImportRoute) bool {
	if route.Prior == 0 {
		return true
	}
	prev := l.prior[route.Prior]
	return prev != nil && prev.AttemptKey == a.Unit.Prior && prev.SubjectKey == v.SubjectKey && prev.CompanyKey == v.CompanyKey && prev.State != "APPLIED" && l.origin(prev, route.Origin, a.Unit.Hire)
}

// origin 业务键由原登记或原工号重算，不从本次回执反填。
func (l ImportLedger) origin(v *ent.HcmPerImportLine, key string, hire bool) bool {
	f := perfile.ImportIdentity{Company: v.CompanyKey}
	if hire {
		r := l.registrations[importID(v.RegistrationID)]
		if r == nil || r.CompanyKey == nil || *r.CompanyKey != f.Company || r.SubjectKey != v.SubjectKey || v.StaffNo != nil || r.RegKey == "" || importID(r.CaseID) != importID(v.CaseID) {
			return false
		}
		f.RegKey = r.RegKey
	} else {
		if v.StaffNo == nil || *v.StaffNo == "" || v.RegistrationID != nil {
			return false
		}
		f.StaffNo = *v.StaffNo
	}
	return f.Origin(v.TenantID) == key
}

// recognizes 0014 待核和核准明细仅用于独立核对，不能替代新人草稿。
func (m ImportMirror) recognizes(state string) bool {
	return state == m.Use || state == "APPLIED" || state == "ACCEPTED" || m.Use == "REVIEW" && (state == "PENDING" || state == "APPROVED")
}

// mirror 受理后的单据可继续流转，首份草稿与独立核对不能互借。
func (l ImportLedger) mirror(v *ent.HcmPerImportLine, m ImportMirror) bool {
	if !m.recognizes(v.State) {
		return false
	}
	c, r := l.commands[m.Command], l.revisions[m.Revision]
	if c == nil || r == nil || c.RequestKey != v.AttemptKey || importID(c.BookID) != v.BookID || r.BookID != v.BookID || r.CaseID != importID(v.CaseID) {
		return false
	}
	if c.ID != importID(v.CommandID) || r.ID != importID(v.RevisionID) || m.CommandCase != r.CaseID || strings.TrimSpace(c.ResultRef) == "" || c.Outcome != "ACCEPTED" && c.Outcome != "COMPLETED" {
		return false
	}
	return l.matchesUse(v, m.Use, r, c)
}

// matchesUse 入职草稿取核实登记，启用名单另核独立核对记录的修订和命令。
func (l ImportLedger) matchesUse(v *ent.HcmPerImportLine, use string, r *ent.HcmRevision, c *ent.HcmCommand) bool {
	if use == "DRAFT" {
		return v.ReviewID == nil && v.RegistrationID != nil
	}
	check := l.reviews[importID(v.ReviewID)]
	return check != nil && check.BookID == v.BookID && check.RevisionID == r.ID && check.CommandID == c.ID
}

// ConfirmsOpening 整组原号必须与文件及待核修订一一对应，不能从本次意见倒推依据。
func (l ImportLedger) ConfirmsOpening(a ImportAttempt, r ImportReceipt, g OpeningGroup) bool {
	k, f := a.Ref, g.Frozen
	if a.Unit.Hire || r.State != "ACCEPTED" && r.State != "APPLIED" || !l.Confirms(a, r) {
		return false
	}
	if g.Review.Tenant != k.Tenant || f.Group != k.Group || f.Attempt != k.Attempt || f.Digest != k.Digest || f.Count != len(a.Items) || len(g.Rows) != f.Count || f.Facts == "" {
		return false
	}
	return l.matchesOpeningRows(g, r.State)
}

// matchesOpeningRows 一人各公司原号须与原组行一一对应。
func (l ImportLedger) matchesOpeningRows(g OpeningGroup, state string) bool {
	rows := map[string]OpeningRow{}
	for _, v := range g.Rows {
		if v.Person != g.Review.Person || v.Number == "" || v.Origin == "" {
			return false
		}
		rows[v.Area.Company] = v
	}
	for _, v := range l.rows[g.Frozen.Group] {
		if !l.openingLine(v, rows[v.CompanyKey], g.Frozen, state) {
			return false
		}
		delete(rows, v.CompanyKey)
	}
	return len(rows) == 0
}

// openingLine 待核依据按原件冻结的依赖摘要核对。失效的核对不得再次采用。
func (l ImportLedger) openingLine(v *ent.HcmPerImportLine, row OpeningRow, f OpeningBasis, state string) bool {
	x := l.reviews[importID(v.ReviewID)]
	if x == nil || x.BasisDigest != f.Facts || v.SubjectKey != row.Person || v.BookID != row.Area.Book || v.StaffNo == nil || *v.StaffNo != row.Number {
		return false
	}
	if state == "ACCEPTED" && (x.State != "PENDING" || x.Verdict != nil || x.DecidedAt != nil) {
		return false
	}
	origin := perfile.ImportIdentity{Company: v.CompanyKey, StaffNo: *v.StaffNo}
	return origin.Origin(v.TenantID) == row.Origin
}
