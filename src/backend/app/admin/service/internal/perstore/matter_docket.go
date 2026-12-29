// 在已锁企业内将原单和修订还原为双向冲突矩阵，禁止借操作人的门店范围过滤。
package perstore

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
	"go-wind-admin/app/admin/service/internal/per"
)

// CheckDocket 在发单、核对、送审、批准和实际生效前复核，退回与查明原尝试不受新冲突阻断。
func CheckDocket(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, action string) error {
	if tx == nil || d == nil || d.TenantID <= 0 || d.SubjectKey == "" {
		return flow.ErrInvalid
	}
	if err := checkProxy(ctx, tx, d, action); err != nil {
		return err
	}
	// 从本账套原修订还原业务意图，不能依赖当前页面的显示状态。
	rev, err := tx.HcmRevision.Query().Where(r.TenantID(d.TenantID), r.BookID(d.BookID), r.ID(d.RevisionID), r.CaseID(d.CaseID)).ForShare().Only(ctx)
	if err != nil {
		return docketError(err)
	}
	next, err := readMatter(d, rev)
	if err != nil {
		return err
	}
	if err = actionStage(&next, action); err != nil {
		return err
	}
	scope := matterScope{owner: d, next: next}
	return scope.check(ctx, tx)
}

// actionStage 预览和实际受理均按将要进入的阶段判断。
func actionStage(m *per.Matter, action string) error {
	switch action {
	case "ISSUE", "LINK":
		if m.Kind != "ENTRY" {
			return flow.ErrConflict
		}
	case "SUBMIT":
		m.Stage = "PENDING"
	case "APPROVE", "DISPATCH":
		m.Stage = "APPROVED"
	default:
		return flow.ErrInvalid
	}
	return nil
}

// check 未填到岗日的旧登记只在无同人事项和工作时可发，不能杜撰日期跳过冲突。
func (s *matterScope) check(ctx context.Context, tx *ent.Tx) error {
	m := s.next
	if m.Kind == "ENTRY" && m.Stage == "ISSUED" && m.Period.From == "" {
		rows, err := s.load(ctx, tx)
		if err == nil && len(rows) != 0 {
			return flow.ErrConflict
		}
		return err
	}
	// 跨单冲突和需退组的结果都不向当前经办披露其他单据。
	result, groups, err := RecheckMatters(ctx, tx, m, s.load)
	if errors.Is(err, orgfacts.ErrConflict) || errors.Is(err, orgfacts.ErrInvalid) {
		return flow.ErrConflict
	}
	if err == nil && (result.Recheck || len(groups) != 0) {
		return flow.ErrConflict
	}
	return err
}

// matterPayload 只读已有的业务日期、调出资料及目标，不对表单明文做二次存储。
type matterPayload struct {
	Payroll *struct {
		NewAmount bool // 换岗时只有单位或币种变动才核准同单新金额
	} // 本次调动的调薪互斥依据
	Replacement *struct {
		Case     int64 // 被替代的现行原单。
		Revision int64 // 直接前件的修订。
	} // 后续替代不再以最初业务根作为生效前件。
	Data         *api.PersonnelDraftData      // 原单入职日期
	Term         *TermProof                   // 有效异动决定
	TransferFrom *api.PersonnelAssignmentView // 变更前工资组
}

// readMatter 实际受理日和原有效日分开，旧修订状态与当前原单阶段不能互换。
func readMatter(d *ent.HcmPerDocket, rev *ent.HcmRevision) (per.Matter, error) {
	kind := d.Kind
	if kind == "IDENTITY" || kind == "CARD" {
		kind = "PROFILE"
	}
	m := per.Matter{Tenant: d.TenantID, ID: d.CaseID, Company: d.CompanyKey, Subject: d.SubjectKey, Kind: kind, Stage: matterStage(d)}
	if rev == nil || d.RevisionID != rev.ID || rev.CaseID != d.CaseID || d.BookID != rev.BookID {
		return m, flow.ErrConflict
	}
	// 换卡原单阶段固定，跨单阶段按该修订的独立核对记录恢复。
	if d.Kind == "CARD" {
		if d.Stage != "CARD" || rev.FormKey != "card" || rev.SubjectKey == nil || *rev.SubjectKey != d.SubjectKey {
			return m, flow.ErrConflict
		}
		return m, nil
	}
	return readDatedMatter(d, rev, m)
}

// readDatedMatter 仅普通业务从原修订解析期间与改动轴。
func readDatedMatter(d *ent.HcmPerDocket, rev *ent.HcmRevision, m per.Matter) (per.Matter, error) {
	// 原修订提供实际改动轴与接收公司，避免只看统一的异动分类。
	var v matterPayload
	if json.Unmarshal(rev.Payload, &v) != nil {
		return m, flow.ErrConflict
	}
	if !v.linkMatter(d, &m) {
		return m, flow.ErrConflict
	}
	// 已冻结的单据优先按核定业务日判断冲突。
	m.Period.From = v.entryDate(d, rev)
	if v.Term != nil {
		return v.termMatter(m)
	}
	return m, nil
}

// entryDate 直接开户的首稿只在原单记录已核准到岗日，已受理修订仍以冻结业务日为准。
func (v matterPayload) entryDate(d *ent.HcmPerDocket, rev *ent.HcmRevision) string {
	if rev.BusinessDate != nil {
		return rev.BusinessDate.Format(time.DateOnly)
	}
	if d.Kind == "ENTRY" && v.Data == nil && d.EffectiveOn != nil && string(rev.Payload) == "{}" {
		return d.EffectiveOn.Format(time.DateOnly)
	}
	return v.Data.GetArrivalDate()
}

// linkMatter 离职替代仅能豁免本次实际替换的直接前件，历史根单不等同于现行批准。
func (v matterPayload) linkMatter(d *ent.HcmPerDocket, m *per.Matter) bool {
	if d.Kind == "EXIT_REPLACE" {
		p := v.Replacement
		if p == nil || p.Case <= 0 || d.ParentRevisionID == nil || p.Revision != *d.ParentRevisionID || v.Term == nil || v.Term.Axis != "EXIT" {
			return false
		}
		m.Parent = p.Case
	} else if d.ParentRevisionID != nil {
		m.Parent = d.RootCaseID
	}
	return true
}

// matterStage 已报到仍属已批准，待核、暂等继续排他。
func matterStage(d *ent.HcmPerDocket) string {
	// 更正恢复后另立的新批准离职以 READY 等待执行，在冲突矩阵中仍属有效批准。
	if d.Kind == "EXIT" && d.Stage == "READY" {
		return "APPROVED"
	}
	switch d.Stage {
	case "FILL", "SUPPLEMENT", "VERIFY", "SUBMIT", "DRAFT":
		return draftMatterStage(d)
	// 待到岗和改期各阶段都属于已批准的原入职，不重新占在办。
	case "ARRIVAL", "ARRIVAL_PLAN", "DATE_APPROVING", "DATE_PENDING", "DATE_BLOCKED", "DATE_APPROVED",
		"DATE_RETURNED", "DATE_WITHDRAWN", "DATE_STOPPED":
		return "APPROVED"
	case "APPROVING":
		return "PENDING"
	case "CHECKING":
		return "UNKNOWN"
	default:
		return d.Stage
	}
}

// draftMatterStage 入职发单即在办，证件更正送审后进入待审。
func draftMatterStage(d *ent.HcmPerDocket) string {
	if d.Kind == "ENTRY" {
		return "ISSUED"
	}
	if d.Kind == "IDENTITY" && d.Stage == "SUBMIT" {
		return "PENDING"
	}
	return "DRAFT"
}

// termMatter 原异动共用 MOVE 登记，必须恢复真实业务轴和受影响首尾日。
func (v matterPayload) termMatter(m per.Matter) (per.Matter, error) {
	p := v.Term
	if p.Company != m.Company || p.Day == "" || m.Period.From != "" && m.Period.From != p.Day {
		return m, flow.ErrConflict
	}
	period, err := p.matterPeriod()
	if err != nil {
		return m, flow.ErrConflict
	}
	// 派出段及改写范围确定后，另按各轴核对目标公司和岗位。
	m.Period, m.ParentSegment, m.Segment = period, p.ParentSegment, p.Segment
	return v.resolveAxis(m)
}

// resolveAxis 离职替代保留关联身份，普通异动仍按冻结的业务轴还原。
func (v matterPayload) resolveAxis(m per.Matter) (per.Matter, error) {
	p := v.Term
	switch p.Axis {
	case "RELATION":
		m.Kind, m.GroupChange = "TYPE", v.Payroll != nil
		m.UnitChange = v.Payroll != nil && v.Payroll.NewAmount
	case "TRANSFER":
		return v.transferMatter(m)
	// 合拆会同时占用两个人员根，需独立核对。
	case "RESOLUTION":
		return v.resolutionMatter(m)
	default:
		if p.Axis == "EXIT" && m.Kind == "EXIT_REPLACE" {
			return m, nil
		}
		m.Kind = map[string]string{"EXIT": "EXIT", "SECONDMENT": "SUPPORT", "PART_TIME": "ADD_PART", "END_PART": "END_PART",
			"END_SUPPORT": "END_SUPPORT", "GRADE": "PROMOTE", "STATUS": "PROBATION", "PAY_BASIS": "PAY"}[p.Axis]
	}
	return m, nil
}

// matterPeriod 离职的生效日是首个不在册日。只有支援、兼岗等普通任职把 Last 当期间末日。
func (p *TermProof) matterPeriod() (orgfacts.Period, error) {
	if p.Axis == "END_PART" || p.Axis == "END_SUPPORT" {
		return per.BusinessPeriod(p.Day, p.NaturalLast)
	}
	if p.Axis != "EXIT" {
		return per.BusinessPeriod(p.Day, p.Last)
	}
	last, err := per.BusinessPeriod(p.Last, p.Last)
	if err != nil || last.Until != p.Day {
		return orgfacts.Period{}, flow.ErrConflict
	}
	// 在办互斥以最后工作日定位，不按首个不在册日解锁。实际锁期另据原雇佣止日核对。
	return orgfacts.Period{From: last.From}, nil
}

// transferMatter 只有跨公司同时占接收公司，调店按原公司业务判断。
func (v matterPayload) transferMatter(m per.Matter) (per.Matter, error) {
	dest := v.Term.Target
	if dest == nil || dest.Company == "" {
		return m, flow.ErrConflict
	}
	m.Kind = "MOVE"
	m.GroupChange = v.TransferFrom == nil || dest.PayGroup != v.TransferFrom.GetPayGroup()
	m.UnitChange = v.Payroll != nil && v.Payroll.NewAmount
	if dest.Company != m.Company {
		m.Kind, m.Target = "TRANSFER", dest.Company
	}
	return m, nil
}

// resolutionMatter 只依赖已锁定的人员键，不把永久号、登录名当作自然人。
func (v matterPayload) resolutionMatter(m per.Matter) (per.Matter, error) {
	p := v.Term.Resolution
	if p == nil || p.FromKey == "" || p.ToKey == "" || m.Subject != p.FromKey && m.Subject != p.ToKey {
		return m, flow.ErrConflict
	}
	m.Kind, m.Other = "MERGE", p.ToKey
	if m.Subject == p.ToKey {
		m.Other = p.FromKey
	}
	if p.Prior != "" {
		m.Kind = "SPLIT"
	}
	return m, nil
}
