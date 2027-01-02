// 当前经办和独立审批分别从同一原单投影，不借用对方的资料权限。
package directory

import (
	"slices"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/policy"
)

// reviewPageAccess 每个资料项均须通过矩阵和当前目录。
type reviewPageAccess struct {
	t      *approvalTicket       // 本次锁内办理
	doc    *ent.HcmPerDocket     // 原单
	fields perstore.FieldVersion // 当期资料权限
	action string                // 实际用途
}

// permitted 原件、安排和结果各自核权，未开放的字段不出现在响应中。
func (a reviewPageAccess) permitted(k string) bool {
	if !a.fields.Matrix.Allows(a.action, k, false) {
		return false
	}
	// 到岗只能查看执行授权已核准的必看安排。
	if a.action == "arrange" {
		return true
	}
	if a.action == "arrivalView" {
		return slices.Contains(per.ArrivalFields(), k)
	}
	t, d := a.t, a.doc
	if a.action == "verify" {
		return t.verifyFieldPermit(t.me, k, "read", t.verificationStep(d))
	}
	// 审批授权受当前步骤限制，交接授权不能替代该步骤。
	if a.action == "approvalView" {
		return t.contactAllowed(k)
	}
	q := followupRequest(t.workSession, t, d, false)
	q.Action, q.Fields = a.action, map[string]string{k: "read"}
	q.State = d.Stage
	return policy.Allows(q, followupGrants(t.workSession, t, q, q.Action))
}

// details 进度和记录只取本次单据，普通状态读取不解封安排。
func (a reviewPageAccess) details(store data.SecretRepo) (EntryPage, error) {
	t, d := a.t, a.doc
	page, err := EntryRecords(t.ctx, t.Tx, d, false)
	if err != nil {
		return EntryPage{}, err
	}
	page.Zone = t.team.Book.TimeZone
	// 进度与当前工作台取同一步骤。
	if item := t.approvalItem(); item != nil {
		progress, err := t.storedProgress(item)
		if err != nil {
			return EntryPage{}, err
		}
		page.Progress, page.Waiting = progress.Label, progress.Waiting
	}
	if err = a.bankStatus(&page); err != nil {
		return EntryPage{}, err
	}
	err = a.arrangement(&page, store)
	return page, err
}

// bankStatus 只在核验结果可见时读核验结论。
func (a reviewPageAccess) bankStatus(page *EntryPage) error {
	t, d := a.t, a.doc
	if a.action == "approvalView" && a.fields.Matrix.Allows("approvalView", "verification", false) {
		yes, err := data.BankVerified(t.ctx, t.Tx, d)
		if err != nil {
			return err
		}
		if yes {
			page.Bank = "已核验"
		}
	}
	return nil
}

// arrangement 仅在实际获权时读取，始终按原单办理绑定留证。
func (a reviewPageAccess) arrangement(page *EntryPage, store data.SecretRepo) error {
	allowed := a.arrangementKeys()
	return a.readArrangement(page, store, allowed)
}

// arrangementKeys 只申请核准的安排字段。
func (a reviewPageAccess) arrangementKeys() map[string]bool {
	allowed := map[string]bool{}
	for _, k := range []string{"company", "store", "department", "position", "supervisor", "date", "relation", "salary", "payGroup", "balance", "exemptReason"} {
		if a.permitted(k) {
			allowed[k] = true
		}
	}
	return allowed
}

// readArrangement 只按实际经办或审批用途解封。
func (a reviewPageAccess) readArrangement(page *EntryPage, store data.SecretRepo, allowed map[string]bool) error {
	// 旧稿没有正式发单凭据，附件所需的工资读权不能单独触发安排解封。
	if len(allowed) == 0 || a.t.body.Issued == nil {
		return nil
	}
	t := a.t
	// 查看证据绑定本次实际登录。
	store.Session = t.Actor
	v, err := (data.SelfEntry{Row: a.doc}).ReviewOffer(t.ctx, t.Tx, store, t.me.BindingID)
	if err != nil {
		return err
	}
	page.Arrangement = visibleTerms(v, allowed)
	if a.action == "arrange" {
		editableTerms(v, page.Arrangement)
	}
	page.Names, err = EntryNames(t.ctx, t.Tx, a.doc, page.Arrangement)
	return err
}

// visibleTerms 工作地从门店获得，金额、计薪单位和币种同权。
func visibleTerms(v per.IssueTerms, allowed map[string]bool) map[string]string {
	s := v.Arrangement
	all := map[string]string{"company": s.Company, "store": s.Store, "department": s.Department, "position": s.Position, "supervisor": s.Supervisor, "date": s.Start, "relation": s.Relation, "salary": s.PayAmount, "payGroup": v.PayGroup, "balance": v.Capacity, "exemptReason": v.Reason}
	out := map[string]string{}
	for k, value := range all {
		if allowed[k] && value != "" {
			out[k] = value
		}
	}
	// 地点和试用期跟随所属字段。
	if allowed["store"] {
		out["worksite"] = s.Location
	}
	if allowed["date"] && s.TrialUntil != "" {
		out["probationEnd"] = s.TrialUntil
	}
	if allowed["salary"] {
		out["unit"], out["currency"] = v.Unit, v.Currency
	}
	return out
}

// approvalDetails 复用锁内审批池的资料版和当前原件查阅会话。
func (p *EntryReviewPage) approvalDetails(t *approvalTicket, store data.SecretRepo) error {
	var err error
	p.Page, err = (reviewPageAccess{t, t.pool.docket, t.pool.fields, "approvalView"}).details(store)
	return err
}

// arrivalInfo 到岗只读必看安排，日期按已落实的改期对照。
func (x *VerifyWork) arrivalInfo(store data.SecretRepo) (EntryPage, error) {
	var page EntryPage
	err := (reviewPageAccess{x.t, x.Doc, x.Fields, "arrivalView"}).arrangement(&page, store)
	if err == nil {
		err = x.currentPlan(&page)
	}
	return page, err
}

// currentPlan 到岗按已落实的改期安排对照，密封的原安排不改写。未改期时沿用原日期。
func (x *VerifyWork) currentPlan(page *EntryPage) error {
	plan, day := page.Arrangement, x.t.entryPlanDay
	// 没有日期读权时两项都不出现，也不去读改期单。
	if day == "" || plan["date"] == "" {
		return nil
	}
	plan["date"] = day
	if plan["probationEnd"] == "" {
		return nil
	}
	// 改期时没有改试用期的，改期单里仍是原批准日。
	last, err := data.EntryPlanTrial(x.t.ctx, x.t.Tx.Client(), x.Doc)
	if err == nil && last != "" {
		plan["probationEnd"] = last
	}
	return err
}

// reviewInfo 见证人只看本次核对资料，不查办理记录。
func (x *VerifyWork) reviewInfo(store data.SecretRepo, purpose string, q *data.EntryUnsealQuery) (EntryPage, error) {
	var page EntryPage
	var err error
	// 到岗不取经办记录，其他用途仍分别核权。
	switch purpose {
	case "ARRIVAL":
		page, err = x.arrivalInfo(store)
	case "VERIFY":
		page, err = (reviewPageAccess{x.t, x.Doc, x.Fields, "verify"}).details(store)
	case "PROXY":
		page, err = (reviewPageAccess{x.t, x.Doc, x.Fields, "proxyFill"}).details(store)
	}
	if err != nil {
		return EntryPage{}, err
	}
	// 到岗、见证等用途即使不读办理记录，逐项结论仍按原单时区展示。
	page.Zone = x.Zone
	// 所有获权读取都先去除已清除的资料。
	page.Cleared, err = q.ExcludeCleared(x.t.ctx, x.t.Tx)
	return page, err
}

// detailAccess 办理详情只对原单经办人开放，按其当前能办的动作核权。
func (x *VerifyWork) detailAccess() (reviewPageAccess, error) {
	d := x.Doc
	if d.OwnerMember != int64(x.Actor.MemberID) || d.OwnerBindingID != x.Actor.BindingID {
		return reviewPageAccess{}, ErrForbidden
	}
	action := "proxyFill"
	if x.pageAllowed("VERIFY") {
		action = "verify"
	} else if !x.t.handlerPermit(x.t.me, action, d.Stage) {
		return reviewPageAccess{}, ErrForbidden
	}
	return reviewPageAccess{x.t, d, x.Fields, action}, nil
}

// revealSalary 点「查看」后只给原单工资，权限与办理详情相同。
func (x *VerifyWork) revealSalary(store data.SecretRepo, page EntryReviewPage) (EntryReviewPage, error) {
	a, err := x.detailAccess()
	if err != nil {
		return EntryReviewPage{}, err
	}
	if !a.permitted("salary") || x.t.body.Issued == nil {
		return EntryReviewPage{}, ErrForbidden
	}
	store.Session = x.t.Actor
	pay, err := (data.SelfEntry{Row: x.Doc}).ReviewSalary(x.t.ctx, x.t.Tx, store, x.t.me.BindingID)
	page.Page.Arrangement = map[string]string{"salary": pay}
	return page, err
}

// maskSalary 办理详情默认不带金额，只标示有这一项，计薪单位和币种照旧。核验和审批不经过这里。
func (p *EntryPage) maskSalary() {
	if p.Arrangement["salary"] == "" {
		return
	}
	delete(p.Arrangement, "salary")
	p.Masked = map[string]string{"salary": ""}
}

// entryDetails 沿用当前办理动作授权，仅原单经办人可查退回说明。
func (x *VerifyWork) entryDetails(store data.SecretRepo, page EntryReviewPage) (EntryReviewPage, error) {
	a, err := x.detailAccess()
	if err != nil {
		return EntryReviewPage{}, err
	}
	// 详情用途不签发原件定位或核验读数。
	store.Session = x.Account
	info, err := a.details(store)
	if err != nil {
		return EntryReviewPage{}, err
	}
	info.maskSalary()
	info.Reasons, err = a.returnNotes(store)
	page.Page, page.DetailsOnly = info, true
	return page, err
}

// returnNotes 只加载获权项目的手工退回说明。
func (a reviewPageAccess) returnNotes(store data.SecretRepo) (map[string]string, error) {
	t := a.t
	form, err := data.EntryFormForDocket(t.ctx, t.Tx, a.doc, t.Now)
	if err != nil {
		return nil, err
	}
	items := map[string]data.FormReturn{}
	for k, item := range form.Content.Returns {
		if a.permitted(k) {
			items[k] = item
		}
	}
	form.Content.Returns = items
	e := data.SelfEntry{Row: a.doc, Form: form}
	return e.ReviewReasons(t.ctx, t.Tx, store, t.me.BindingID)
}
