// 批量装配镜像关联，缺一行或任一归属不符即拒绝整组。
package perstore

import (
	"context"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcase"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpergroup"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
)

// mirrorGroup 保存排序后的完整输入和批量读取索引。
type mirrorGroup struct {
	rows      []mirrorLoaded
	dockets   map[int64]*ent.HcmPerDocket
	revisions map[int64]*ent.HcmRevision
	cases     map[int64]*ent.HcmCase
	lines     map[int64][]*ent.HcmPerImportLine
	reviews   map[int64]*ent.HcmPerReview
	commands  map[int64]*ent.HcmCommand
}

// loadMirrorGroup 先排序并收集全部键，再按表批量读取，禁止循环查库。
func loadMirrorGroup(ctx context.Context, tx *ent.Tx, input []MirrorReview) (*mirrorGroup, error) {
	g := &mirrorGroup{dockets: map[int64]*ent.HcmPerDocket{}, revisions: map[int64]*ent.HcmRevision{}, cases: map[int64]*ent.HcmCase{},
		lines: map[int64][]*ent.HcmPerImportLine{}, reviews: map[int64]*ent.HcmPerReview{}, commands: map[int64]*ent.HcmCommand{}}
	if err := g.order(input); err != nil {
		return nil, err
	}
	if err := g.read(ctx, tx); err != nil {
		return nil, err
	}
	return g, g.validate(ctx, tx)
}

// order 固定账套顺序并排除重复、跨组及空引用。
func (g *mirrorGroup) order(input []MirrorReview) error {
	tenant, group := input[0].Revision.Tenant, input[0].Revision.Group
	books := map[int64]bool{}
	for _, row := range input {
		if !row.Revision.validRef(tenant, group) || books[row.Revision.Book] {
			return flow.ErrConflict
		}
		books[row.Revision.Book] = true
		g.rows = append(g.rows, mirrorLoaded{input: row})
	}
	slices.SortFunc(g.rows, func(a, b mirrorLoaded) int { return int(a.input.Revision.Book - b.input.Revision.Book) })
	return nil
}

// read 一次取回所有镜像及授权命令，任何缺行都在内存校验中拒绝。
func (g *mirrorGroup) read(ctx context.Context, tx *ent.Tx) error {
	if err := g.readDockets(ctx, tx); err != nil {
		return err
	}
	if err := g.readRevisions(ctx, tx); err != nil {
		return err
	}
	if err := g.readCases(ctx, tx); err != nil {
		return err
	}
	if err := g.readLines(ctx, tx); err != nil {
		return err
	}
	return g.readCommands(ctx, tx)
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

// readLines 按登记组和镜像批量读取关联，再读取对应的待核事项。
func (g *mirrorGroup) readLines(ctx context.Context, tx *ent.Tx) error {
	lines, err := tx.HcmPerImportLine.Query().Where(hcmperimportline.TenantID(g.tenant()), hcmperimportline.GroupID(g.group())).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range lines {
		if row.RevisionID == nil {
			return flow.ErrConflict
		}
		g.lines[*row.RevisionID] = append(g.lines[*row.RevisionID], row)
	}
	for id := range g.lines {
		slices.SortFunc(g.lines[id], func(a, b *ent.HcmPerImportLine) int { return int(a.ID - b.ID) })
	}
	return g.readReviews(ctx, tx)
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

// readCommands 逐账套核对办理和核对命令的真实归属。
func (g *mirrorGroup) readCommands(ctx context.Context, tx *ent.Tx) error {
	var ids []int64
	for _, row := range g.rows {
		ids = append(ids, row.input.Maker.Command, row.input.Checker.Command)
	}
	rows, err := tx.HcmCommand.Query().Where(hcmcommand.TenantID(g.tenant()), hcmcommand.IDIn(ids...)).All(ctx)
	for _, row := range rows {
		g.commands[row.ID] = row
	}
	return err
}

// validate 逐镜像复核全部关联和双方独立资格。
func (g *mirrorGroup) validate(ctx context.Context, tx *ent.Tx) error {
	if len(g.lines) != len(g.rows) {
		return flow.ErrConflict
	}
	if err := g.validateGroup(ctx, tx); err != nil {
		return err
	}
	for i := range g.rows {
		if err := g.validateMirror(&g.rows[i]); err != nil {
			return err
		}
	}
	return nil
}

// validateGroup 登记组本身必须存在，其真实账套和可选原单也在本组内。
func (g *mirrorGroup) validateGroup(ctx context.Context, tx *ent.Tx) error {
	row, err := tx.HcmPerGroup.Query().Where(hcmpergroup.TenantID(g.tenant()), hcmpergroup.ID(g.group())).Only(ctx)
	if ent.IsNotFound(err) {
		return flow.ErrConflict
	}
	if err != nil || !g.hasBook(row.BookID) {
		return flow.ErrConflict
	}
	if row.CaseID == nil {
		return nil
	}
	for _, item := range g.rows {
		if item.input.Revision.Case == *row.CaseID && row.RevisionID != nil && item.input.Revision.Revision == *row.RevisionID {
			return nil
		}
	}
	return flow.ErrConflict
}

// validateMirror 每账套分别核对业务、版本、身份、授权和自然人回避。
func (g *mirrorGroup) validateMirror(row *mirrorLoaded) error {
	if err := g.attach(row); err != nil {
		return err
	}
	if err := g.validateBusiness(row); err != nil {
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
	row.review = g.reviews[*row.lines[0].ReviewID]
	if row.review == nil {
		return flow.ErrConflict
	}
	for _, line := range row.lines {
		if line.ReviewID == nil || *line.ReviewID != row.review.ID {
			return flow.ErrConflict
		}
	}
	return nil
}

// validateBusiness 镜像、登记组、员工、公司和原单必须一致且仍待核。
func (g *mirrorGroup) validateBusiness(row *mirrorLoaded) error {
	ref, d, r, v := row.input.Revision, row.docket, row.revision, row.review
	c := g.cases[ref.Case]
	if c == nil || c.BusinessCode != "PER" || c.CompanyKey != d.CompanyKey || c.CurrentNo != r.RevisionNo || d.CaseID != ref.Case || d.RevisionID != ref.Revision ||
		r.CaseID != ref.Case || r.BookID != ref.Book || r.Version != ref.Expected || r.ApprovalState != "PENDING" || r.CurrentStep == nil || *r.CurrentStep != 1 ||
		r.FlowRuleID == nil || r.SubmittedAt == nil || r.SubmitterBindingID == nil || r.Snapshot == nil || r.AcceptNo == nil ||
		v.BookID != ref.Book || v.RevisionID != ref.Revision || v.Version != ref.Expected || v.State != "PENDING" || v.ProofID != nil ||
		v.CheckMemberID != nil || v.CheckBindingID != nil || v.CheckActorKey != nil || v.CheckPrincipalKey != nil || v.CheckCommandID != nil {
		return flow.ErrConflict
	}
	for _, line := range row.lines {
		if line.State != "PENDING" || line.CaseID == nil || *line.CaseID != ref.Case || line.BookID != ref.Book ||
			line.SubjectKey != d.SubjectKey || line.CompanyKey == "" || line.ReviewID == nil || *line.ReviewID != v.ID {
			return flow.ErrConflict
		}
	}
	return g.validateSameGroup(row)
}

// validateSameGroup 同组只能有一个主体和核对类别，命令也必须属于本账套。
func (g *mirrorGroup) validateSameGroup(row *mirrorLoaded) error {
	first := g.rows[0]
	if row.docket.SubjectKey != first.docket.SubjectKey || row.review.Kind != first.review.Kind || row.review.Kind == "" || row.review.BasisDigest != first.review.BasisDigest {
		return flow.ErrConflict
	}
	if row.input.Maker.Command == row.input.Checker.Command || !g.command(row.input.Maker.Command, row.input.Revision.Book) || !g.command(row.input.Checker.Command, row.input.Revision.Book) {
		return flow.ErrConflict
	}
	return nil
}

// validateAuthority 原办理人与库内来源一致，双方各自覆盖本镜像并双向回避。
func (g *mirrorGroup) validateAuthority(row *mirrorLoaded) error {
	m, c, v := row.input.Maker, row.input.Checker, row.review
	if v.MemberID != m.Member || v.BindingID != m.Binding || v.ActorKey != m.Actor || v.CommandID != m.Command || stringValue(v.PrincipalKey) != m.Principal ||
		row.revision.OwnerMemberID != m.Member || row.revision.OwnerBindingID != m.Binding || row.revision.SubmitterBindingID == nil || *row.revision.SubmitterBindingID != m.Binding ||
		row.docket.OwnerMember != m.Member || row.docket.OwnerBindingID != m.Binding {
		return flow.ErrForbidden
	}
	var areas []MirrorArea
	for _, line := range row.lines {
		if line.CommandID == nil || *line.CommandID != m.Command {
			return flow.ErrForbidden
		}
		areas = append(areas, MirrorArea{Book: row.docket.BookID, Company: line.CompanyKey, Store: row.docket.OrgID})
		if row.docket.OtherOrgID != nil {
			areas = append(areas, MirrorArea{Book: row.docket.BookID, Company: line.CompanyKey, Store: *row.docket.OtherOrgID})
		}
	}
	excluded := append(slices.Clone(row.input.Excluded), row.docket.SubjectKey)
	if !m.covers(areas) || !c.covers(areas) || !m.independent(excluded, c) || !c.independent(excluded, m) {
		return flow.ErrForbidden
	}
	return nil
}

// command 只接受本账套已受理或已完成的真实命令。
func (g *mirrorGroup) command(id, book int64) bool {
	row := g.commands[id]
	return row != nil && row.BookID != nil && *row.BookID == book && (row.Outcome == "ACCEPTED" || row.Outcome == "COMPLETED")
}

// hasBook 登记组的真实账套必须有业务镜像。
func (g *mirrorGroup) hasBook(book int64) bool {
	return slices.ContainsFunc(g.rows, func(row mirrorLoaded) bool { return row.input.Revision.Book == book })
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
