// 人事原单的办理指针与冻结修订分开。只从数据库中按原单号查得当前登记。
package directory

import (
	"fmt"
	"strings"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// matchesDocket 双重核对当前修订关联。接手只能改新稿责任人，不能改写已送审的原始身份。
func (t *approvalTicket) matchesDocket(d *ent.HcmPerDocket) bool {
	c, r := t.record, t.row
	if d == nil || !docketRevisionMatches(d, c, r) || d.ID <= 0 || d.RootCaseID <= 0 || d.Version <= 0 {
		return false
	}
	// 只有原单和改动单的前序关系匹配时，才重验经办身份。
	if !t.matchesDocketScope(d) || (d.RootCaseID == c.ID) != (d.ParentRevisionID == nil) {
		return false
	}
	if d.OwnerEpoch > 1 {
		// 已获准接手的原单保留最初提交身份，重送时按实际指派重验。
		return t.owners != nil && d.ID == t.owners.docket.ID && t.owners.forRevision(r) == t.Value.Owner && t.Value.Owner.BindingID > 0
	}
	return r.ApprovalState != "DRAFT" || d.OwnerBindingID == r.OwnerBindingID && d.OwnerMember == r.OwnerMemberID
}

// matchesDocketScope 取原单公司、门店和各项办理代次，未建档时允许登记键代替正式人员编号。
func (t *approvalTicket) matchesDocketScope(d *ent.HcmPerDocket) bool {
	return docketKind(t.row.FormKey, d.Kind) && d.CompanyKey == t.record.CompanyKey && d.OrgID > 0 && fmt.Sprint(d.OrgID) == t.body.Store &&
		d.SubjectKey != "" && d.SubjectKey == strings.TrimSpace(d.SubjectKey) && d.OwnerEpoch > 0 && d.FillEpoch > 0 && d.MatchEpoch > 0
}

// docketKind 已登记的异动允许统一 MOVE 类别，仍由原修订区分异动、调动和支援步骤。
func docketKind(form, kind string) bool {
	if form == "exit" && (exitAction(kind) || kind == "EXIT_REPLACE") {
		return true
	}
	return kind == strings.ToUpper(form) || form == "entry" && kind == "ENTRY_DATE" || form == "profile" && kind == "IDENTITY" || kind == "MOVE" && (form == "term" || form == "transfer" || form == "secondment")
}

// docketSnapshot 仅冻结版本、稳定引用和授权依据摘要，不把新的明文抄入原件。
type docketSnapshot struct {
	Number       string `json:"number,omitempty"` // 只记号额结论，原号码仍在号主及正式工作。
	ID           int64  // 原办理记录。
	Root         int64  // 最初原单。
	Parent       int64  // 关联改动的原始修订。
	Version      int64  // 办理版本。
	OwnerEpoch   int64  // 经办代次。
	MatchEpoch   int64  // 查重代次。
	FillEpoch    int64  // 填写代次。
	Company      int64  // 经办公司资料版。
	Store        int64  // 经办门店资料版。
	OtherCompany int64  // 接收公司资料版。
	OtherStore   int64  // 接收门店资料版。
	Basis        string // 发起时的原始依据。
	Scope        string // 当前动作授权范围。
	Source       string // 申请根、修订与业务明细。
	Form         string // 本人、核实和原件的受控引用摘要。
}

// prepareDocket 仅在有办理登记的原单追加核验，旧审批不伪造登记。
func (t *approvalTicket) prepareDocket(action string) error {
	if t.owners == nil {
		return nil
	}
	d := t.owners.docket
	if !t.matchesDocket(d) || t.pool != nil && (t.pool.docket.ID != d.ID || t.pool.docket.Version != d.Version) {
		return ErrConflict
	}
	// 替代退撤后只能在原单重新申请。
	if d.Kind == "EXIT_REPLACE" && (action == "SUBMIT" || action == "REVISE") {
		return ErrConflict
	}
	return t.checkDocketAction(d, action)
}

// checkDocketAction 审批冲突检查后，按原申请种类重验依据。
func (t *approvalTicket) checkDocketAction(d *ent.HcmPerDocket, action string) error {
	// 退回和撤回仍需允许释放原单，只有将继续办理的请求复核冲突。
	if t.body.ExitLink != nil {
		return t.reviewExitLink(action)
	}
	if action == "SUBMIT" || action == "APPROVE" {
		if err := t.checkHandledEntry(d, action); err != nil {
			return err
		}
	}
	return t.prepareDocketAction(d, action)
}

// prepareDocketAction 关联改期沿用原工号，其他批准仍核验号额。
func (t *approvalTicket) prepareDocketAction(d *ent.HcmPerDocket, action string) error {
	switch action {
	case "APPROVE":
		if t.dateChild() {
			return t.recheckDateParent()
		}
		return t.recheckApproval(d)
	case "SUBMIT":
		return t.prepareDocketVersions(d)
	}
	return nil
}

// recheckApproval 正式调入先核准接收岗和工资责任，再用同一份接收依据检查工号。
func (t *approvalTicket) recheckApproval(d *ent.HcmPerDocket) error {
	if d.Kind == "EXIT_REPLACE" {
		return t.recheckReplacement()
	}
	if t.registeredMove() {
		if err := t.recheckMove(); err != nil {
			return err
		}
	}
	return t.approvalNumber()
}

// prepareDocketVersions 送审前读取实际版本，门店恢复沿用公司版也有独立的门店版号。
func (t *approvalTicket) prepareDocketVersions(d *ent.HcmPerDocket) error {
	basis, err := t.docketVersions(d)
	if err != nil {
		return err
	}
	t.docketBasis = basis
	return t.checkSubmissionPolicy()
}

// checkHandledEntry 独立终审人不得替接手经办人补足范围，退回和撤回不受影响。
func (t *approvalTicket) checkHandledEntry(d *ent.HcmPerDocket, action string) error {
	if err := perstore.CheckDocket(t.ctx, t.Tx, d, action); err != nil {
		return err
	}
	if err := t.approvalPeriods(d, action); err != nil {
		return err
	}
	if action == "APPROVE" && t.row.FormKey == "entry" && !t.dateChild() {
		return t.namesReady()
	}
	return nil
}

// checkSubmissionPolicy 按送审时的账套自然日核对整套签发节点，随后才按同店或跨店选择实际步骤。
func (t *approvalTicket) checkSubmissionPolicy() error {
	if !t.requireApprovalPolicy || t.row.FlowRuleID != nil {
		return nil
	}
	loc, err := time.LoadLocation(t.team.Book.TimeZone)
	if err != nil {
		return err
	}
	// 唯一规则和稳定键已由 selectRule 验证，禁止改按预计到岗日借用未来版本。
	now := t.Now.In(loc)
	q := perstore.Lookup{Tenant: t.row.TenantID, Book: t.row.BookID, Store: t.body.Store,
		Day: time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC),
		Key: t.fixed.row.RuleKey, Version: int64(t.fixed.row.RevisionNo)}
	return q.CheckApprovalRule(t.ctx, t.Tx.Client(), t.fixed.rule)
}

// docketCompanies 送审、接手和执行都按批准来源核对登记，不能以重复本店代替空的另一门店。
func (t *approvalTicket) docketCompanies(d *ent.HcmPerDocket) ([]string, error) {
	companies := []string{d.CompanyKey}
	p := t.body.Term
	if p != nil && p.Target != nil && (p.Store != t.body.Store || p.Company != d.CompanyKey) {
		return nil, ErrConflict
	}
	if dest := p.OtherSide(); dest != nil {
		if d.OtherOrgID == nil || fmt.Sprint(*d.OtherOrgID) != dest.Store {
			return nil, ErrConflict
		}
		companies = append(companies, dest.Company)
	} else if d.OtherOrgID != nil {
		return nil, ErrConflict
	}
	return companies, nil
}

// docketVersions 调动、支援须同一次查询中复核两侧公司与门店，不按当前选中账套替代。
func (t *approvalTicket) docketVersions(d *ent.HcmPerDocket) (*docketSnapshot, error) {
	companies, err := t.docketCompanies(d)
	if err != nil {
		return nil, err
	}
	// 一笔读取覆盖全部已获授权的目标公司。
	versions, err := perstore.LoadFieldVersions(t.ctx, t.Tx.Client(), d.TenantID, companies)
	if err != nil {
		return nil, err
	}
	return t.resolveDocketVersions(d, versions, companies)
}

// resolveDocketVersions 缺任何一侧的生效配置即阻止提交。
func (t *approvalTicket) resolveDocketVersions(d *ent.HcmPerDocket, versions perstore.FieldVersions, companies []string) (*docketSnapshot, error) {
	v, ok := versions.Resolve(d.CompanyKey, d.OrgID)
	if !ok {
		return nil, ErrConflict
	}
	// 原件和版本一起进入本次凭据。
	s := t.docketProof(d)
	s.Company, s.Store = v.Company, v.Store
	if d.OtherOrgID != nil {
		o, found := versions.Resolve(companies[1], *d.OtherOrgID)
		if !found {
			return nil, ErrConflict
		}
		s.OtherCompany, s.OtherStore = o.Company, o.Store
	}
	return s, nil
}

// docketProof 时间只用来核实时效，凭据绑定真实授权及其范围，不能把每次预览时钟当作版本。
func (t *approvalTicket) docketProof(d *ent.HcmPerDocket) *docketSnapshot {
	q := t.approvalRequest(t.me, "entry", "submit", "DRAFT")
	q.At = time.Time{}
	return &docketSnapshot{ID: d.ID, Root: d.RootCaseID, Parent: valueOf(d.ParentRevisionID), Version: d.Version,
		OwnerEpoch: d.OwnerEpoch, FillEpoch: d.FillEpoch, MatchEpoch: d.MatchEpoch, Basis: d.BasisDigest,
		Scope:  orgDigest(q, d.CompanyKey, d.OrgID, d.OtherOrgID, t.me.Rows),
		Source: orgDigest(d.RootCaseID, d.CaseID, d.RevisionID, t.sourceKind(), t.body.Key, t.body.Version, t.body.Digest),
		Form:   orgDigest(d.SubjectKey, d.PersonID, d.EmploymentID, d.Stage, d.AllowedFields, d.Form)}
}

// docketMove 新审批池在关闭原修订前再核对原件、办理代次和后继号，预览及确认共用。
func (t *approvalTicket) docketMove(q *api.PersonnelApprovalAction) (per.ApprovalMove, error) {
	move, err := t.approvalDecision(q)
	if err != nil || t.pool == nil || !move.ReleaseSeat {
		return move, err
	}
	v := t.Value
	owner, ok := t.currentHandler()
	if !ok {
		return per.ApprovalMove{}, ErrConflict
	}
	// 固定流程给出的关单结果与按不可变原件还原的进度必须完全一致。
	r := perstore.DocketRevision{Record: t.record, Row: t.row, Docket: t.owners.docket, Progress: v, Owner: owner}
	closed, err := r.Return(flow.Decision{Action: q.Action, Actor: workActor(t.me), Authorized: true, Number: v.Number, ExpectedVersion: v.Version,
		Generation: v.Generation, Reason: q.Reason, Pool: t.pool.plan, Route: t.pool.current, Exceptional: q.Action == "EXCEPTION_RETURN"})
	if err != nil {
		return per.ApprovalMove{}, err
	}
	if closed != move.Next {
		return per.ApprovalMove{}, ErrConflict
	}
	return move, nil
}
