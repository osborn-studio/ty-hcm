// 批量装配镜像关联及其全部明细，缺一行或任一归属不符即拒绝整组。
package perstore

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdelegation"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperitem"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersonbinding"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgscope"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// itemKey 以来源账套和原件标识定位一条冻结原件。
type itemKey struct {
	book int64 // 来源账套
	id   int64 // 原件标识
}

// mirrorGroup 保存排序后的完整输入和批量读取索引。
type mirrorGroup struct {
	verdict   mirrorVerdict                     // 本次全组统一的核对结论
	rows      []mirrorLoaded                    // 按业务账套排序的镜像
	source    *ent.HcmPerGroup                  // 原批的唯一受理组
	dockets   map[int64]*ent.HcmPerDocket       // 办理主单
	revisions map[int64]*ent.HcmRevision        // 镜像修订
	cases     map[int64]*ent.HcmCase            // 本组原单
	lines     map[int64][]*ent.HcmPerImportLine // 按修订归集的全量明细
	reviews   map[int64]*ent.HcmPerReview       // 待核事项
	commands  map[int64]*ent.HcmCommand         // 双人命令
	items     map[itemKey]*ent.HcmPerItem       // 来源账套中的原件
	now       time.Time                         // 本事务的数据库核权时刻
}

// loadMirrorGroup 先排序并收集全部键，再按表批量读取，禁止循环查库。
func loadMirrorGroup(ctx context.Context, tx *ent.Tx, input []MirrorReview, now time.Time) (*mirrorGroup, error) {
	g := &mirrorGroup{dockets: map[int64]*ent.HcmPerDocket{}, revisions: map[int64]*ent.HcmRevision{}, cases: map[int64]*ent.HcmCase{},
		lines: map[int64][]*ent.HcmPerImportLine{}, reviews: map[int64]*ent.HcmPerReview{}, commands: map[int64]*ent.HcmCommand{},
		items: map[itemKey]*ent.HcmPerItem{}, now: now}
	if err := g.order(input); err != nil {
		return nil, err
	}
	if err := g.read(ctx, tx); err != nil {
		return nil, err
	}
	return g, g.validate(ctx, tx)
}

// order 固定账套顺序并排除重复、跨组、空引用及重复传入的明细。
func (g *mirrorGroup) order(input []MirrorReview) error {
	tenant, group := input[0].Revision.Tenant, input[0].Revision.Group
	books := map[int64]bool{}
	for _, row := range input {
		if !row.Revision.validRef(tenant, group) || books[row.Revision.Book] {
			return flow.ErrConflict
		}
		if !row.validLines() {
			return flow.ErrInvalid
		}
		// 排序副本，后续与库内同序行号逐个比对，重复或错挂都会破坏一一对应。
		row.Lines = slices.Clone(row.Lines)
		slices.SortFunc(row.Lines, func(a, b MirrorLine) int { return cmp.Compare(a.Line, b.Line) })
		books[row.Revision.Book] = true
		g.rows = append(g.rows, mirrorLoaded{input: row})
	}
	slices.SortFunc(g.rows, func(a, b mirrorLoaded) int { return cmp.Compare(a.input.Revision.Book, b.input.Revision.Book) })
	return nil
}

// read 一次取回所有镜像、明细、原件及授权命令，任何缺行都在内存校验中拒绝。
func (g *mirrorGroup) read(ctx context.Context, tx *ent.Tx) error {
	steps := []func(context.Context, *ent.Tx) error{g.readDockets, g.readRevisions, g.readCases, g.readGroup, g.readLines, g.readItems, g.readReviews, g.readCommands}
	for _, step := range steps {
		if err := step(ctx, tx); err != nil {
			return err
		}
	}
	return nil
}

// readDockets 批量读取实际办理对象、公司和门店。
func (g *mirrorGroup) readDockets(ctx context.Context, tx *ent.Tx) error {
	ids := mirrorIDs(g.rows, func(r mirrorLoaded) int64 { return r.input.Revision.Revision })
	rows, err := tx.HcmPerDocket.Query().Where(hcmperdocket.TenantID(g.tenant()), hcmperdocket.RevisionIDIn(ids...)).All(ctx)
	for _, row := range rows {
		g.dockets[row.RevisionID] = row
	}
	return err
}

// readRevisions 批量读取待核修订及其预期版本。
func (g *mirrorGroup) readRevisions(ctx context.Context, tx *ent.Tx) error {
	ids := mirrorIDs(g.rows, func(r mirrorLoaded) int64 { return r.input.Revision.Revision })
	rows, err := tx.HcmRevision.Query().Where(hcmrevision.TenantID(g.tenant()), hcmrevision.IDIn(ids...)).All(ctx)
	for _, row := range rows {
		g.revisions[row.ID] = row
	}
	return err
}

// readCases 批量读取原单，防止跨公司或跨原单拼接。
func (g *mirrorGroup) readCases(ctx context.Context, tx *ent.Tx) error {
	ids := mirrorIDs(g.rows, func(r mirrorLoaded) int64 { return r.input.Revision.Case })
	rows, err := tx.HcmCase.Query().Where(hcmcase.TenantID(g.tenant()), hcmcase.IDIn(ids...)).All(ctx)
	for _, row := range rows {
		g.cases[row.ID] = row
	}
	return err
}

// readGroup 原批只允许挂接本账套的真实修订，其他账套通过明细关联。
func (g *mirrorGroup) readGroup(ctx context.Context, tx *ent.Tx) error {
	source, err := tx.HcmPerGroup.Query().Where(hcmpergroup.TenantID(g.tenant()), hcmpergroup.ID(g.group())).Only(ctx)
	if err != nil {
		return mirrorConflict(err)
	}
	// 待核组须已选定且登记了原单与修订，失败、已采用及未选组不能再核对。
	if source.SelectedAt == nil || (source.State != "SELECTED" && source.State != "ACCEPTED") || source.CaseID == nil || source.RevisionID == nil {
		return flow.ErrConflict
	}
	// 受理账套必须是本次业务账套之一，不得填入另一账套的原单。
	for _, row := range g.rows {
		ref := row.input.Revision
		if source.BookID == ref.Book && *source.CaseID == ref.Case && *source.RevisionID == ref.Revision {
			g.source = source
			return nil
		}
	}
	return flow.ErrConflict
}

// readLines 原批与受理账套固定，明细按稳定标识排序，业务账套在各自修订上复核。
func (g *mirrorGroup) readLines(ctx context.Context, tx *ent.Tx) error {
	lines, err := tx.HcmPerImportLine.Query().Where(hcmperimportline.TenantID(g.tenant()), hcmperimportline.GroupID(g.group())).
		Order(ent.Asc(hcmperimportline.FieldID)).All(ctx)
	if err != nil {
		return err
	}
	if len(lines) == 0 || strings.TrimSpace(lines[0].AttemptKey) == "" {
		return flow.ErrConflict
	}
	// 不能先按来源账套过滤明细，否则会漏掉错挂的原件。
	for _, row := range lines {
		if row.RevisionID == nil || row.ReviewID == nil || row.AttemptKey != lines[0].AttemptKey ||
			row.SourceBookID != g.source.BookID || row.BatchID != g.source.BatchID {
			return flow.ErrConflict
		}
		g.lines[*row.RevisionID] = append(g.lines[*row.RevisionID], row)
	}
	return g.readAttempt(ctx, tx, lines)
}

// readAttempt 企业内反查同一次尝试的全部行号，另一个尝试键的退组历史不参与。
func (g *mirrorGroup) readAttempt(ctx context.Context, tx *ent.Tx, lines []*ent.HcmPerImportLine) error {
	ids, err := tx.HcmPerImportLine.Query().Where(hcmperimportline.TenantID(g.tenant()), hcmperimportline.AttemptKey(lines[0].AttemptKey)).
		Order(ent.Asc(hcmperimportline.FieldID)).IDs(ctx)
	if err != nil {
		return err
	}
	// 两次查询必须逐个行号相等，不只比较数量。
	if !slices.EqualFunc(ids, lines, func(id int64, line *ent.HcmPerImportLine) bool { return id == line.ID }) {
		return flow.ErrConflict
	}
	return nil
}

// readItems 按来源账套批量读取冻结原件，供逐条核对登记组和摘要。
func (g *mirrorGroup) readItems(ctx context.Context, tx *ent.Tx) error {
	// 按冻结组独立取全集，不能用可能缺行的明细反向限制原件。
	rows, err := tx.HcmPerItem.Query().Where(hcmperitem.TenantID(g.tenant()), hcmperitem.BookID(g.source.BookID),
		hcmperitem.GroupID(g.group())).All(ctx)
	if err != nil {
		return err
	}
	// 每份原件只能对应一条明细，后续再逐条核对来源、原行号和摘要。
	total := 0
	for _, lines := range g.lines {
		total += len(lines)
	}
	if len(rows) != total {
		return flow.ErrConflict
	}
	// 保留复合键，错挂其他来源账套的明细不能借用同号原件。
	for _, row := range rows {
		g.items[itemKey{row.BookID, row.ID}] = row
	}
	return nil
}

// readReviews 批量读取登记组关联的待核事项。
func (g *mirrorGroup) readReviews(ctx context.Context, tx *ent.Tx) error {
	var reviewIDs []int64
	for _, lines := range g.lines {
		for _, line := range lines {
			if line.ReviewID != nil {
				reviewIDs = append(reviewIDs, *line.ReviewID)
			}
		}
	}
	rows, err := tx.HcmPerReview.Query().Where(hcmperreview.TenantID(g.tenant()), hcmperreview.IDIn(reviewIDs...)).All(ctx)
	for _, row := range rows {
		g.reviews[row.ID] = row
	}
	return err
}

// readCommands 在企业锁内一次取回双方命令，单独归集不能重复使用的核对命令。
func (g *mirrorGroup) readCommands(ctx context.Context, tx *ent.Tx) error {
	ids := make([]int64, 0, 2*len(g.rows))
	checks := make([]int64, 0, len(g.rows))
	for _, row := range g.rows {
		ids = append(ids, row.input.Maker.Command, row.input.Checker.Command)
		checks = append(checks, row.input.Checker.Command)
	}
	rows, err := tx.HcmCommand.Query().Where(hcmcommand.TenantID(g.tenant()), hcmcommand.IDIn(ids...)).All(ctx)
	if err != nil {
		return err
	}
	// 真实命令按原号索引，核验双方时不再逐行查库。
	for _, row := range rows {
		g.commands[row.ID] = row
	}
	return g.checkUnusedCommands(ctx, tx, checks)
}

// checkUnusedCommands 按企业反查所有组，不能只检查本次镜像中的审核和证据。
func (g *mirrorGroup) checkUnusedCommands(ctx context.Context, tx *ent.Tx, checks []int64) error {
	used, err := tx.HcmPerReview.Query().Where(hcmperreview.TenantID(g.tenant()), hcmperreview.CheckCommandIDIn(checks...)).Exist(ctx)
	if err != nil {
		return err
	}
	if used {
		return flow.ErrConflict
	}
	// 即使审核未引用该命令，历史证据占用也禁止生成新的决定。
	used, err = tx.HcmPerEvidence.Query().Where(hcmperevidence.TenantID(g.tenant()), hcmperevidence.CommandIDIn(checks...)).Exist(ctx)
	if err != nil {
		return err
	}
	if used {
		return flow.ErrConflict
	}
	return nil
}

// validate 逐镜像复核全部关联、明细和双方独立资格，最后核对门店归属。
func (g *mirrorGroup) validate(ctx context.Context, tx *ent.Tx) error {
	// 登记组里出现本次未包含的账套即为漏账套。
	if len(g.lines) != len(g.rows) {
		return flow.ErrConflict
	}
	for i := range g.rows {
		if err := g.validateMirror(&g.rows[i]); err != nil {
			return err
		}
	}
	// 原办理记录和双方核权输入已对齐，再核命令身份与真实门店。
	if err := g.validateActors(ctx, tx); err != nil {
		return err
	}
	return g.validateStores(ctx, tx)
}

// validateMirror 每账套分别核对业务、明细、版本、身份、授权和自然人回避。
func (g *mirrorGroup) validateMirror(row *mirrorLoaded) error {
	if err := g.attach(row); err != nil {
		return err
	}
	if err := g.validateBusiness(row); err != nil {
		return err
	}
	if err := g.validateLines(row); err != nil {
		return err
	}
	return g.validateAuthority(row)
}

// attach 将批量结果一一对应，任何缺失都不能补造镜像。
func (g *mirrorGroup) attach(row *mirrorLoaded) error {
	ref := row.input.Revision
	row.docket, row.revision, row.lines = g.dockets[ref.Revision], g.revisions[ref.Revision], g.lines[ref.Revision]
	if row.docket == nil || row.revision == nil || len(row.lines) == 0 || row.lines[0].ReviewID == nil {
		return flow.ErrConflict
	}
	// 同一修订的全部明细共用一份待核事项，逐行审核号在 lineConsistent 核对。
	row.review = g.reviews[*row.lines[0].ReviewID]
	if row.review == nil {
		return flow.ErrConflict
	}
	return nil
}

// validateBusiness 镜像、登记组、员工、公司和原单必须一致且仍待核。
func (g *mirrorGroup) validateBusiness(row *mirrorLoaded) error {
	ref, d, r := row.input.Revision, row.docket, row.revision
	c := g.cases[ref.Case]
	// 原单只能关联本账套、本公司的当前修订。
	if c == nil || c.BookID != ref.Book || d.BookID != ref.Book || c.BusinessCode != "PER" || c.CompanyKey != d.CompanyKey ||
		c.CurrentNo != r.RevisionNo || d.CaseID != ref.Case || d.RevisionID != ref.Revision {
		return flow.ErrConflict
	}
	// 修订和审核必须同时处于本次预期的待核版本。
	if !ref.pendingRevision(r) || !ref.pendingReview(row.review) {
		return flow.ErrConflict
	}
	return g.validateSameGroup(row)
}

// pendingRevision 待核镜像必须已受理，仍有第一步、冻结规则和提交快照。
func (ref MirrorRevision) pendingRevision(r *ent.HcmRevision) bool {
	// 缺失提交绑定属于受理记录不完整，只有绑定存在后才判断办理人是否相符。
	return r.CaseID == ref.Case && r.BookID == ref.Book && r.Version == ref.Expected && r.ApprovalState == "PENDING" &&
		r.CurrentStep != nil && *r.CurrentStep == 1 && r.FlowRuleID != nil && r.SubmittedAt != nil && r.SubmitterBindingID != nil &&
		r.Snapshot != nil && r.AcceptNo != nil
}

// pendingReview 核对人、代理、命令和核对凭据须全部未填写。
func (ref MirrorRevision) pendingReview(v *ent.HcmPerReview) bool {
	return v.BookID == ref.Book && v.RevisionID == ref.Revision && v.Version == ref.Expected && v.State == "PENDING" && v.ProofID == nil &&
		v.CheckMemberID == nil && v.CheckBindingID == nil && v.CheckActorKey == nil && v.CheckPrincipalKey == nil && v.CheckCommandID == nil
}

// validateLines 库内每条明细与传入一一对应，行、原件、修订、主体、公司和状态逐条一致。
func (g *mirrorGroup) validateLines(row *mirrorLoaded) error {
	// 传入的明细集合必须与库内该镜像的全部明细完全相等。
	if len(row.input.Lines) != len(row.lines) {
		return flow.ErrConflict
	}
	// 主单公司只需在同一账套中核一次，避免每条异公司明细反复扫描全组。
	if len(row.lines) > 0 && !slices.ContainsFunc(row.lines, func(r *ent.HcmPerImportLine) bool { return r.CompanyKey == row.docket.CompanyKey }) {
		return flow.ErrConflict
	}
	for i, line := range row.lines {
		passed := row.input.Lines[i]
		item := g.items[itemKey{line.SourceBookID, line.ItemID}]
		if passed.Line != line.ID || !lineConsistent(line, row, item) || !originConsistent(line, passed, item, g.group()) || !lineScope(line.CompanyKey, passed.Areas) {
			return flow.ErrConflict
		}
	}
	return nil
}

// lineConsistent 明细的修订、原单、账套、主体、公司、审核引用和状态须与镜像一致。
func lineConsistent(line *ent.HcmPerImportLine, row *mirrorLoaded, item *ent.HcmPerItem) bool {
	ref, d, v := row.input.Revision, row.docket, row.review
	return line.State == "PENDING" && line.CaseID != nil && *line.CaseID == ref.Case && *line.RevisionID == ref.Revision && line.BookID == ref.Book &&
		line.SubjectKey == d.SubjectKey && (line.CompanyKey == d.CompanyKey || openingCompany(line, item, row)) && line.ReviewID != nil && *line.ReviewID == v.ID
}

// originConsistent 传入的原件须与本组冻结原件的行号、登记组和摘要一致。
func originConsistent(line *ent.HcmPerImportLine, passed MirrorLine, item *ent.HcmPerItem, group int64) bool {
	return line.ItemID == passed.Item && item != nil && item.GroupID == group && item.RowNo == line.RowNo && item.Digest == passed.Digest
}

// lineScope 传入的门店范围必须与明细同属一家公司。
func lineScope(company string, areas []MirrorArea) bool {
	return !slices.ContainsFunc(areas, func(a MirrorArea) bool { return a.Company != company })
}

// validateSameGroup 同组只能有一个主体和核对类别，命令也必须属于本账套。
func (g *mirrorGroup) validateSameGroup(row *mirrorLoaded) error {
	first := g.rows[0]
	if row.docket.SubjectKey != first.docket.SubjectKey || row.review.Kind != first.review.Kind || row.review.Kind == "" || row.review.BasisDigest != first.review.BasisDigest {
		return flow.ErrConflict
	}
	// 受理动作由办理环节固定，不能按调用方提供的权限名称推断。
	m, c, ref := row.input.Maker, row.input.Checker, row.input.Revision
	if m.Command == c.Command || !g.command(ref, m, "PER_SUBMIT") || !g.command(ref, c, "PER_REVIEW") {
		return flow.ErrConflict
	}
	return nil
}

// matchesMaker 审核来源、镜像责任人、提交绑定及主单经办必须能追溯到同一份原办理授权。
func (row *mirrorLoaded) matchesMaker(m MirrorAuthority) bool {
	v, r := row.review, row.revision
	return v.MemberID == m.Member && v.BindingID == m.Binding && v.ActorKey == m.Actor && v.CommandID == m.Command && stringValue(v.PrincipalKey) == m.Principal &&
		r.OwnerMemberID == m.Member && r.OwnerBindingID == m.Binding && r.SubmitterBindingID != nil && *r.SubmitterBindingID == m.Binding &&
		row.docket.OwnerMember == m.Member && row.docket.OwnerBindingID == m.Binding
}

// validateAuthority 双方各自以单份授权覆盖主单和每条明细，并双向回避。
func (g *mirrorGroup) validateAuthority(row *mirrorLoaded) error {
	m, c := row.input.Maker, row.input.Checker
	if !row.matchesMaker(m) {
		return flow.ErrForbidden
	}
	// 每条明细的办理命令都须是本镜像的原办理来源。
	if slices.ContainsFunc(row.lines, func(line *ent.HcmPerImportLine) bool {
		return line.CommandID == nil || *line.CommandID != m.Command
	}) {
		return flow.ErrForbidden
	}
	// 本人和历史经办人均不能通过委托绕开回避。
	areas := row.areas()
	excluded := append(slices.Clone(row.input.Excluded), row.docket.SubjectKey)
	if !m.covers(areas) || !c.covers(areas) || !m.independent(excluded, c) || !c.independent(excluded, m) {
		return flow.ErrForbidden
	}
	return nil
}

// areas 本镜像须被同一份授权完整覆盖的范围：主单门店及每条明细的门店。
func (row *mirrorLoaded) areas() []MirrorArea {
	d := row.docket
	areas := []MirrorArea{{Book: d.BookID, Company: d.CompanyKey, Store: d.OrgID}}
	// 调动类的接收店同样须在授权之内。
	if d.OtherOrgID != nil {
		areas = append(areas, MirrorArea{Book: d.BookID, Company: d.CompanyKey, Store: *d.OtherOrgID})
	}
	for _, line := range row.input.Lines {
		areas = append(areas, line.Areas...)
	}
	return areas
}

// validateStores 办理时刻主单和每条明细的门店都须属于所报账套，沿用组织范围与账套映射的有效期及下级规则。
func (g *mirrorGroup) validateStores(ctx context.Context, tx *ent.Tx) error {
	if g.tenant() > math.MaxUint32 {
		return flow.ErrInvalid
	}
	view, err := orgscope.Load(ctx, tx.Client(), orgscope.Query{TenantID: uint32(g.tenant()), At: g.now, Books: g.books()})
	if err != nil {
		return mirrorConflict(err)
	}
	// 没有组织版本时 End 会沿用旧目录。镜像必须有真实账套映射才能核对。
	if !view.RequiresPeriod("STORE") {
		return flow.ErrConflict
	}
	for i := range g.rows {
		if !g.rows[i].storesCovered(view, g.now) {
			return flow.ErrConflict
		}
	}
	return nil
}

// storesCovered 复用有效期、启用状态及包含下级的账套组织映射。
func (row *mirrorLoaded) storesCovered(view *orgscope.View, at time.Time) bool {
	for _, area := range row.areas() {
		store := scopecatalog.Object{Kind: "STORE", Key: strconv.FormatInt(area.Store, 10)}
		if _, ok := view.End(strconv.FormatInt(area.Book, 10), store, at); !ok {
			return false
		}
	}
	return true
}

// books 本组全部业务账套。
func (g *mirrorGroup) books() []int64 {
	return mirrorIDs(g.rows, func(r mirrorLoaded) int64 { return r.input.Revision.Book })
}

// command 按受理时的账套、动作和修订查验命令，实际账号另按绑定批量复核。
func (g *mirrorGroup) command(ref MirrorRevision, actor MirrorAuthority, action string) bool {
	row := g.commands[actor.Command]
	if row == nil || row.BookID == nil || *row.BookID != ref.Book || row.ActionCode != action {
		return false
	}
	// 原单可能已有多次修订，命令对象和修订号回执必须同时指向本次办理。
	revision := strconv.FormatInt(ref.Revision, 10)
	return (row.Outcome == "ACCEPTED" || row.Outcome == "COMPLETED") && row.ResultRef == revision &&
		(row.ObjectKey == "case:"+strconv.FormatInt(ref.Case, 10) || row.ObjectKey == "revision:"+revision)
}

// mirrorActors 受理身份使用账号和绑定，核对证据使用该绑定归并后的自然人。
type mirrorActors struct {
	bindings map[int64]*ent.HcmPersonBinding // 锁内有效绑定
	users    map[int64]int64                 // 本企业成员对应的账号
	aliases  map[string]string               // 企业内历史身份归并
	proxies  map[int64]*ent.HcmDelegation    // 受托命令对应的委托原件
}

// validateActors 两方每个账套的原命令均须匹配当次真实身份。
func (g *mirrorGroup) validateActors(ctx context.Context, tx *ent.Tx) error {
	a := mirrorActors{bindings: map[int64]*ent.HcmPersonBinding{}, users: map[int64]int64{}, proxies: map[int64]*ent.HcmDelegation{}}
	if err := a.load(ctx, tx, g); err != nil {
		return err
	}
	// 输入中的自然人键仍用于双向回避，不能用它比较账号受理键。
	for _, row := range g.rows {
		for _, actor := range []MirrorAuthority{row.input.Maker, row.input.Checker} {
			if !a.matches(g.commands[actor.Command], actor) {
				return flow.ErrConflict
			}
		}
	}
	return nil
}

// load 先找命令引用的委托，再一次读齐实际人和委托人。
func (a *mirrorActors) load(ctx context.Context, tx *ent.Tx, g *mirrorGroup) error {
	ids := make([]int64, 0, 2*len(g.rows))
	var delegated []int64
	for _, row := range g.rows {
		for _, actor := range []MirrorAuthority{row.input.Maker, row.input.Checker} {
			ids = append(ids, actor.Binding)
			if actor.Principal != "" {
				delegated = append(delegated, actor.Binding)
			}
		}
	}
	// 只有代理命令需要加载本组涉及的有效委托。
	if len(delegated) != 0 {
		if err := a.loadProxies(ctx, tx, g, delegated); err != nil {
			return err
		}
		for _, d := range a.proxies {
			ids = append(ids, d.PrincipalBindingID)
		}
	}
	return a.loadPeople(ctx, tx, g, ids)
}

// loadProxies 只取本组账套和业务的有效委托，原件号还需逐命令匹配。
func (a *mirrorActors) loadProxies(ctx context.Context, tx *ent.Tx, g *mirrorGroup, ids []int64) error {
	rows, err := tx.HcmDelegation.Query().Where(hcmdelegation.TenantID(g.tenant()), hcmdelegation.BookIDIn(g.books()...),
		hcmdelegation.BusinessCode("PER"), hcmdelegation.DelegateBindingIDIn(ids...), hcmdelegation.ValidFromLTE(g.now),
		hcmdelegation.ValidUntilGT(g.now), hcmdelegation.Or(hcmdelegation.RevokedAtIsNil(), hcmdelegation.RevokedAtGT(g.now))).All(ctx)
	for _, row := range rows {
		a.proxies[row.ID] = row
	}
	return err
}

// loadPeople 绑定跨企业共用，成员必须来自当前企业。
func (a *mirrorActors) loadPeople(ctx context.Context, tx *ent.Tx, g *mirrorGroup, ids []int64) error {
	rows, err := tx.HcmPersonBinding.Query().Where(hcmpersonbinding.IDIn(ids...), hcmpersonbinding.EndedAtIsNil(), hcmpersonbinding.BoundAtLTE(g.now)).All(ctx)
	if err != nil {
		return err
	}
	var users []uint32
	for _, row := range rows {
		a.bindings[row.ID] = row
		users = append(users, uint32(row.UserID))
	}
	// 同一账号的不同成员不得互借受理键。
	members, err := tx.Membership.Query().Where(membership.TenantID(uint32(g.tenant())), membership.UserIDIn(users...)).Select(membership.FieldUserID).All(ctx)
	if err != nil {
		return err
	}
	for _, m := range members {
		a.users[int64(m.ID)] = int64(*m.UserID)
	}
	a.aliases, err = PersonnelAliases(ctx, tx, g.tenant())
	return err
}

// matches 对齐人事命令的实际账号、成员、绑定代次，受托时还原当次双方。
func (a *mirrorActors) matches(cmd *ent.HcmCommand, actor MirrorAuthority) bool {
	b := a.bindings[actor.Binding]
	if b == nil || a.users[actor.Member] != b.UserID || PolicyPerson(b.PersonKey, a.aliases) != actor.Actor {
		return false
	}
	key := fmt.Sprintf("u:%d:m:%d:b:%d", b.UserID, actor.Member, b.ID)
	if actor.Principal == "" {
		return cmd.ActorKey == key
	}
	// 只用后缀定位原件，最终按库内事实重建完整键，拒绝残缺或多余内容。
	var id int64
	if _, err := fmt.Sscanf(cmd.ActorKey, key+":d:%d", &id); err != nil {
		return false
	}
	d := a.proxies[id]
	if d == nil || d.BookID != *cmd.BookID || d.DelegateMemberID != actor.Member || d.DelegateBindingID != b.ID {
		return false
	}
	p := a.bindings[d.PrincipalBindingID]
	return p != nil && a.users[d.PrincipalMemberID] == p.UserID && PolicyPerson(p.PersonKey, a.aliases) == actor.Principal &&
		cmd.ActorKey == fmt.Sprintf("%s:d:%d:p:%d", key, d.ID, p.ID)
}

// tenant 返回已验证的同组企业。
func (g *mirrorGroup) tenant() int64 { return g.rows[0].input.Revision.Tenant }

// group 返回已验证的同组登记组。
func (g *mirrorGroup) group() int64 { return g.rows[0].input.Revision.Group }

// mirrorIDs 提取排序后的镜像标识。
func mirrorIDs(rows []mirrorLoaded, pick func(mirrorLoaded) int64) []int64 {
	out := make([]int64, len(rows))
	for i, row := range rows {
		out[i] = pick(row)
	}
	return out
}

// stringValue 统一空委托与未发生的委托。
func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
