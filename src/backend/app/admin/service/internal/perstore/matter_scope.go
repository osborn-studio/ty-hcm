// 按企业、当前根和真实工作批量还原冲突，不跨修订拼接日期与状态。
package perstore

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperemployment"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// matterScope 每次办理重新读取，绝不跨事务复用预览数据。
type matterScope struct {
	pageDocs map[int]*ent.HcmPerDocket // 仅经办预览保留实际在办原单，工作和派出事实不作单号展示
	owner    *ent.HcmPerDocket         // 原单
	next     per.Matter                // 本次业务意图
	people   []int64                   // 当前人员及被合并档案
	keys     []string                  // 归根前后的主体
	rows     []per.Matter              // 全部相关事实，均不可直接显示
}

// load 企业控制行已锁，原单、修订、雇佣和派出段各自批量核验。
func (x *matterScope) load(ctx context.Context, tx *ent.Tx) ([]per.Matter, error) {
	if err := x.subjects(ctx, tx); err != nil {
		return nil, err
	}
	if err := x.dockets(ctx, tx); err != nil {
		return nil, err
	}
	// 未迁移的合拆在受理时只占来源，不能因没有原单指针而跳过。
	if err := x.legacyResolutions(ctx, tx); err != nil {
		return nil, err
	}
	if len(x.people) > 0 {
		if err := x.jobs(ctx, tx); err != nil {
			return nil, err
		}
	}
	return x.rows, nil
}

// subjects 未核实的登记仅按登记键比较，明确的档案另读所有已合并原人。
func (x *matterScope) subjects(ctx context.Context, tx *ent.Tx) error {
	x.keys = []string{x.next.Subject}
	if x.next.Other != "" {
		x.keys = append(x.keys, x.next.Other)
	}
	if x.owner.PersonID == nil && x.next.Other == "" && x.next.Kind == "ENTRY" {
		return nil
	}
	// 按正式归属和业务引用一次找齐两侧的当前人员。
	roots, err := tx.HcmPerPerson.Query().Where(p.TenantID(x.next.Tenant), p.Or(p.IDIn(idOf(x.owner.PersonID)...), p.PersonKeyIn(x.keys...))).ForShare().All(ctx)
	if err != nil {
		return err
	}
	if len(roots) == 0 {
		if x.owner.PersonID == nil && x.next.Other == "" {
			return nil
		}
		return flow.ErrConflict
	}
	return x.aliases(ctx, tx, roots)
}

// idOf 尚未关联的原单不能以零号查人。
func idOf(id *int64) []int64 {
	if id == nil {
		return nil
	}
	return []int64{*id}
}

// aliases 保留旧人员的键和工作，但不能把另一公司的同名员工并入。
func (x *matterScope) aliases(ctx context.Context, tx *ent.Tx, roots []*ent.HcmPerPerson) error {
	ids := make([]int64, 0, len(roots))
	for _, row := range roots {
		if row.CanonicalID != nil {
			ids = append(ids, *row.CanonicalID)
		} else {
			ids = append(ids, row.ID)
		}
	}
	// 沿根批量纳入被合并的原档案，旧键上的工作也参与核对。
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(x.next.Tenant), p.Or(p.IDIn(ids...), p.CanonicalIDIn(ids...))).ForShare().All(ctx)
	if err != nil {
		return err
	}
	for _, v := range rows {
		x.keys = append(x.keys, v.PersonKey)
		x.people = append(x.people, v.ID)
	}
	return nil
}

// dockets 暂等、未知、别的公司及别的账套也纳入，按当前原单指针读修订。
func (x *matterScope) dockets(ctx context.Context, tx *ent.Tx) error {
	docs, err := tx.HcmPerDocket.Query().Where(d.TenantID(x.next.Tenant), d.CaseIDNEQ(x.next.ID),
		d.StageNotIn("APPLIED", "TERMINATED", "COMPLETED", "CANCELLED", "VOID"),
		d.Or(d.SubjectKeyIn(x.keys...), d.PersonIDIn(x.people...), x.reverseResolution)).ForShare().All(ctx)
	if err != nil || len(docs) == 0 {
		return err
	}
	// 先汇总在办修订，再从同一事务读取所有相关业务内容。
	ids := make([]int64, 0, len(docs))
	for _, v := range docs {
		ids = append(ids, v.RevisionID)
	}
	rows, err := tx.HcmRevision.Query().Where(r.TenantID(x.next.Tenant), r.IDIn(ids...)).ForShare().All(ctx)
	if err != nil {
		return err
	}
	cards, err := loadCardStages(ctx, tx, docs)
	if err != nil {
		return err
	}
	return x.appendMatters(docs, rows, cards)
}

// appendMatters 已退异动不占用，退回的入职仍在；旧主体归入本次锁内判定的根。
func (x *matterScope) appendMatters(docs []*ent.HcmPerDocket, revs []*ent.HcmRevision, cards cardStages) error {
	byID := map[int64]*ent.HcmRevision{}
	for _, r := range revs {
		byID[r.ID] = r
	}
	for _, row := range docs {
		if row.Kind != "ENTRY" && row.Kind != "CARD" && (matterStage(row) == "DRAFT" || row.Stage == "RETURNED" || row.Stage == "WITHDRAWN") {
			continue
		}
		// 冻结业务与在办登记相互校验，关联不全不能当作无冲突。
		if err := x.appendDocket(row, byID[row.RevisionID], cards); err != nil {
			return err
		}
	}
	return nil
}

// appendDocket 普通原单按办理阶段，换卡按当前修订的独立核对进度。
func (x *matterScope) appendDocket(row *ent.HcmPerDocket, rev *ent.HcmRevision, cards cardStages) error {
	// 名单原单不在冲突矩阵里，一律按独立核对结果判断，不能当作无法识别的单据。
	if row.Kind == "REVIEW" {
		return x.checkOpeningReview(row, rev)
	}
	m, err := readMatter(row, rev)
	if err != nil {
		return err
	}
	// 证件或姓名更正批准时同事务采用现值并释放占用，已办单不再阻止后续补卡。
	if row.Kind == "IDENTITY" && row.Stage == "APPROVED" && rev.FormKey == "profile" && rev.ApprovalState == "APPROVED" {
		return nil
	}
	if row.Kind == "CARD" {
		return x.appendCard(row, rev, cards, m)
	}
	if x.pageDocs != nil && row.BookID == x.owner.BookID && (row.Kind == "MOVE" || row.Kind == "EXIT") {
		x.pageDocs[len(x.rows)] = row
	}
	x.appendRelated(m)
	return nil
}

// appendCard 未提交和结案的换卡不参与冲突，也不影响发单的空集合判断。
func (x *matterScope) appendCard(row *ent.HcmPerDocket, rev *ent.HcmRevision, cards cardStages, m per.Matter) error {
	stage, err := cards.stage(row, rev)
	if err != nil {
		return err
	}
	if stage == "DRAFT" || stage == "CLOSED" {
		return nil
	}
	m.Stage = stage
	x.appendRelated(m)
	return nil
}

// checkOpeningReview 名单原单采用后仍保留 REVIEW 阶段，入职、异动和离职都按实际独立核对结果判断占用。
func (x *matterScope) checkOpeningReview(row *ent.HcmPerDocket, rev *ent.HcmRevision) error {
	if rev == nil || rev.FormKey != "review" || rev.BookID != row.BookID || rev.CaseID != row.CaseID || rev.ID != row.RevisionID || rev.SubjectKey == nil || *rev.SubjectKey != row.SubjectKey {
		return flow.ErrConflict
	}
	// 成功采用与核准同笔提交，已建的工作由现职校验另行核对。待核不能透露其他公司原件。
	if rev.ApprovalState == "APPROVED" {
		return nil
	}
	// 名单说明写的是发起入职，别的单据只给通用提示。
	if x.next.Kind != "ENTRY" {
		return flow.ErrConflict
	}
	return EntryConflict{opening: rev.ApprovalState == "PENDING" && x.ownOpening(row)}
}

// ownOpening 仅当名单由本次发单人在同一账套、同一门店亲自送交时，才可说明冲突来自名单。
func (x *matterScope) ownOpening(row *ent.HcmPerDocket) bool {
	o := x.owner
	return row.BookID == o.BookID && row.OrgID == o.OrgID && row.OwnerMember == o.OwnerMember && row.OwnerBindingID == o.OwnerBindingID
}

// jobs 工作按实际生效与失效日查重。只看当前在职会漏掉追溯期冲突。
func (x *matterScope) jobs(ctx context.Context, tx *ent.Tx) error {
	jobs, err := tx.HcmPerEmployment.Query().Where(e.TenantID(x.next.Tenant), e.PersonIDIn(x.people...)).ForShare().All(ctx)
	if err != nil || len(jobs) == 0 {
		return err
	}
	// 保留工作到公司的映射，后续支援需按派出工作的实际公司核查。
	ids := make([]int64, 0, len(jobs))
	companies := map[int64]string{}
	for _, v := range jobs {
		ids = append(ids, v.ID)
		companies[v.ID] = v.EmployerKey
		x.rows = append(x.rows, x.fact(v.ID, "WORK", v.EmployerKey, workPeriod(v.ValidFrom, v.ValidUntil)))
	}
	segments, err := tx.HcmPerSegment.Query().Where(s.TenantID(x.next.Tenant), s.EmploymentIDIn(ids...), s.ReplacedByIsNil()).ForShare().All(ctx)
	if err != nil {
		return err
	}
	return x.supports(companies, segments)
}

// supports 必须定位实际派出岗位，不按同店或同日猜测。
func (x *matterScope) supports(companies map[int64]string, rows []*ent.HcmPerSegment) error {
	byID := map[int64]*ent.HcmPerSegment{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	for _, v := range rows {
		if v.Kind != "SECONDMENT" {
			continue
		}
		// 派出主岗缺失时不能推定支援与本次改动无关。
		if v.ParentID == nil || byID[*v.ParentID] == nil || byID[*v.ParentID].EmploymentID != v.EmploymentID {
			return flow.ErrConflict
		}
		m := x.fact(v.ID, "SUPPORT", companies[v.EmploymentID], workPeriod(v.ValidFrom, v.ValidUntil))
		m.ParentSegment = byID[*v.ParentID].SegmentNo
		x.rows = append(x.rows, m)
	}
	return nil
}

// fact 历史工作和支援是已生效事实，不占用其他在办类型。
func (x *matterScope) fact(id int64, kind, company string, period orgfacts.Period) per.Matter {
	return per.Matter{Tenant: x.next.Tenant, Subject: x.next.Subject, ID: id, Kind: kind, Stage: "EFFECTIVE", Company: company, Period: period}
}

// workPeriod 已持久化的截止日是首个失效日，不能重复加一。
func workPeriod(from time.Time, until *time.Time) orgfacts.Period {
	p := orgfacts.Period{From: from.Format(time.DateOnly)}
	if until != nil {
		p.Until = until.Format(time.DateOnly)
	}
	return p
}
