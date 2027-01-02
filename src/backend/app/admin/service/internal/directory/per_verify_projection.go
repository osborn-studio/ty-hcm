// 按本次任务核准原件及核验所需的字段。只读状态不能取得资料。
package directory

import (
	"context"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"slices"
)

// EntryReviewPage 只在本次读取中使用。原件对外仅投影编号、类别和版本。
type EntryReviewPage struct {
	Controls            *api.EntryVerificationView         // 行详情的审批定位与动作
	DetailsOnly         bool                               // 办理详情不投影核验项目
	Page                EntryPage                          // 当前用途下的办理详情
	Recognized          map[per.PhotoField]string          `json:"-"` // 仅本次已留痕的核验读数
	Readings            map[per.PhotoField]per.PhotoResult // 限当前核验人及已授权原件的逐项提示
	State               VerifyState                        // 当版状态
	Files               []per.Original                     // 当前获准件
	Values              map[string]string                  `json:"-"` // 已有字段值
	Checked             map[string]int64                   // 共用资料确认版
	Disputed            []string                           // 有权处理的异议项
	Reason              string                             // 签署的代录事由类别
	VerifiedAttachments []string                           // 本次审批可见的已核验附件项目
}

// ApprovalPage 按实际待办核实当前池和审批人，逐项核准联系方式、证件和已核验附件状态。
func (a OriginalAccess) ApprovalPage(ctx context.Context, id int64) (EntryReviewPage, error) {
	var page EntryReviewPage
	err := a.Workflow.runPERScope(ctx, &data.PERApprovalScope{Case: id}, false, func(x *workSession) error {
		// 从头再来时不能带着上一次读到一半的清单。
		page = EntryReviewPage{}
		rows, err := x.approvalTickets(id)
		if err != nil || len(rows) != 1 {
			return ErrForbidden
		}
		t := rows[0]
		route, err := t.approvalOriginalRoute()
		if err != nil {
			return err
		}
		// 审批资料只走待办池中的当前证件集合。
		page.Files, err = a.Repo().ApprovalFiles(x.ctx, x.Tx, route)
		if err != nil {
			return err
		}
		return page.approvalNotice(t, a.Store)
	})
	return page, err
}

// approvalNotice 审批只给出材料通过状态、签署时的原因类别及确认状态。
func (p *EntryReviewPage) approvalNotice(t *approvalTicket, store data.SecretRepo) error {
	d := t.pool.docket
	p.State = VerifyState{Case: d.CaseID, Revision: d.RevisionID, Stage: d.Stage, Mode: d.FillMode, Version: d.Version, Epoch: d.FillEpoch}
	if err := p.approvalDetails(t, store); err != nil {
		return err
	}
	// 只从本人当前审批来源读取资料并留证。
	if err := p.approvalContact(t, store); err != nil {
		return err
	}
	if err := p.approvalAttachments(t); err != nil {
		return err
	}
	return p.approvalResponse(t)
}

// approvalResponse 普通本人单查实际提交事实，重开及代录仍须单独确认。
func (p *EntryReviewPage) approvalResponse(t *approvalTicket) error {
	d := t.pool.docket
	needed, err := perstore.NeedsEntryConfirmation(t.ctx, t.Tx, d)
	if err != nil {
		return err
	}
	if !needed {
		if d.Kind == "ENTRY" && d.FillMode == "SELF" && slices.ContainsFunc(p.Page.Records, func(r *api.EntryPageRecord) bool { return r.Action == "提交资料" }) {
			p.State.Person.Response = "SUBMITTED"
		}
		return nil
	}
	// 独立确认不得从已经失效的提交记录中继承。
	record, err := perstore.ProxyStatus(t.ctx, t.Tx, d)
	if err != nil {
		return err
	}
	p.State.Person.Response, p.Reason = record.Response, record.Reason
	return nil
}

// ReviewPage 只有明示用途才加载本步授权的内容，保留不带用途的状态回读。
func (x *VerifyWork) ReviewPage(ctx context.Context, purpose string, store data.SecretRepo) (EntryReviewPage, error) {
	state, err := x.ReadVerifyState(ctx)
	if err != nil {
		return EntryReviewPage{}, err
	}
	// 只读核验状态也会返回结论时刻，未选择资料用途时同样需要业务时区。
	page := EntryReviewPage{State: state, Page: EntryPage{Zone: x.Zone}}
	if purpose == "" {
		return page, nil
	}
	if purpose == "DETAIL" {
		return x.entryDetails(store, page)
	}
	if !x.pageAllowed(purpose) {
		return EntryReviewPage{}, ErrForbidden
	}
	return x.loadReviewPage(ctx, purpose, store, page)
}

// loadReviewPage 已核本次用途，逐项筛选资料、照片和提示后再投影。
func (x *VerifyWork) loadReviewPage(ctx context.Context, purpose string, store data.SecretRepo, page EntryReviewPage) (EntryReviewPage, error) {
	form, err := data.EntryFormForDocket(ctx, x.t.Tx, x.Doc, x.Now)
	if err != nil {
		return EntryReviewPage{}, err
	}
	// 先按用途裁剪字段，剔除清除项后才开始解封。
	store.Session = x.Account
	q := x.reviewFields(form, purpose)
	page.Page, err = x.reviewInfo(store, purpose, &q)
	if err != nil {
		return EntryReviewPage{}, err
	}
	page.Values, err = (data.EntryUnseal{Store: store}).ReviewValues(ctx, x.t.Tx, q, x.Actor.BindingID)
	if err != nil {
		return EntryReviewPage{}, err
	}
	page.include(x, purpose, q)
	// 代录、见证、普通状态及独立审批不取机器提示。
	if purpose == "VERIFY" {
		batch := data.ReviewReadings{Docket: x.Doc, Jobs: x.readingJobs(page), Files: page.Files, Binding: x.Actor.BindingID}
		page.Readings, page.Recognized, err = batch.Read(ctx, x.t.Tx, store)
	}
	return page, err
}

// pageAllowed 当面核对不限定原经办。核验和代录均须仍是本单经办。
func (x *VerifyWork) pageAllowed(purpose string) bool {
	d := x.Doc
	if purpose == "WITNESS" {
		_, ok := x.WitnessRight()
		return d.Stage == "ARRIVAL" && perstore.EntryConfirmationAllowed(x.t.ctx, x.t.Tx, d) && ok
	}
	// 核验和代录均须本人仍持有原单。
	if d.OwnerMember != int64(x.Actor.MemberID) || d.OwnerBindingID != x.Actor.BindingID {
		return false
	}
	switch purpose {
	case "VERIFY":
		return x.t.verificationStep(d) == "VERIFY" && x.t.handlerPermit(x.t.me, "verify", "VERIFY")
	case "PROXY":
		return d.FillMode == "PROXY" && x.t.handlerPermit(x.t.me, "proxyFill", d.Stage)
	}
	return false
}

// reviewFields 按本步职责和当前门店资料矩阵逐叶求交，未写入的字段不读取。
func (x *VerifyWork) reviewFields(f data.EntryForm, purpose string) data.EntryUnsealQuery {
	q := data.EntryUnsealQuery{Docket: x.Doc, Form: f, Fields: []string{"name", "phone", "identity.kind", "identity.number", "bank.name", "bank.number"}}
	for _, key := range q.Fields {
		if f.Content.Fields[key].Ref > 0 && x.pageField(purpose, key) {
			q.Allowed = append(q.Allowed, key)
		}
	}
	return q
}

// pageField 当面核对已在入口核全套授权，代录和核验分别检查本次用途。
func (x *VerifyWork) pageField(purpose, key string) bool {
	switch purpose {
	// 到岗人仅核对必看身份资料和证件，拒绝其他材料及卡片。
	case "ARRIVAL":
		return slices.Contains(per.ArrivalFields(), key) && x.Fields.Matrix.Allows("arrivalView", key, false)
	case "WITNESS":
		return x.Fields.Matrix.Allows("inPerson", key, false)
	case "PROXY":
		_, ok := x.FieldRight("proxyFill", []string{key})
		return ok
	default:
		return x.Fields.Matrix.Allows("verify", key, false) && x.t.verifyFieldPermit(x.t.me, key, verifyItemPurpose(key), x.t.verificationStep(x.Doc))
	}
}

// include 代录重认只列可核对字段，核验原件按当前页资料类别逐件筛选。
func (p *EntryReviewPage) include(x *VerifyWork, purpose string, q data.EntryUnsealQuery) {
	if purpose == "PROXY" {
		p.Files = x.proxyFiles(q.Form.Content)
		p.Checked = map[string]int64{}
		// 只向具备安排读取权的代录人提供当前只读安排版次。
		if q.Form.Content.ArrangementConfirmation("arrangement") && x.Fields.Matrix.Allows("arrange", "salary", false) {
			p.Checked["arrangement"] = q.Form.Content.Offer
		}
		for _, key := range q.Allowed {
			if item := q.Form.Content.Returns[key]; item.ReadOnly {
				p.Checked[key] = item.Edition
			}
		}
	} else {
		p.Files = x.pageFiles(purpose)
	}
	// 原始争议项用于逐项认可，核验状态本身不授予查看权。
	for _, key := range p.State.Person.Disputed {
		if slices.Contains(q.Allowed, key) || x.pageField(purpose, key) {
			p.Disputed = append(p.Disputed, key)
		}
	}
}

// pageFiles 当前目录及授权矩阵均允许才能给出定位。打开和展示时再次检查。
func (x *VerifyWork) pageFiles(purpose string) []per.Original {
	var out []per.Original
	for _, f := range data.ReviewFiles(x.Doc) {
		key := per.OriginalField(f.Category)
		if purpose == "WITNESS" && key != "identity.photo" && key != "bank.photo" {
			continue
		}
		// 混合附件的定位与实际打开使用同一完整授权。
		if fields := per.AttachmentFields(f.Category); fields != nil && !x.attachmentPermit(fields) {
			continue
		}
		if !x.pageField(purpose, key) {
			continue
		}
		if set, err := data.VerifyOriginal(x.Doc, f.ID, f.Edition); err == nil && set.Valid("VERIFY") {
			out = append(out, f)
		}
	}
	return out
}

// approvalAttachments 在实际审批资格内按本店资料设置裁剪结果，不要求审批人有原件查阅权。
func (p *EntryReviewPage) approvalAttachments(t *approvalTicket) error {
	d := t.pool.docket
	keys, err := data.VerifiedAttachments(t.ctx, t.Tx, d)
	if err != nil || len(keys) == 0 {
		return err
	}
	versions, err := perstore.LoadFieldVersions(t.ctx, t.Tx.Client(), d.TenantID, []string{d.CompanyKey})
	if err != nil {
		return err
	}
	// 审批列关闭核验结果或材料项时只隐藏提示，不改变批准条件。
	fields, ok := versions.Resolve(d.CompanyKey, d.OrgID)
	if ok && fields.Matrix.Allows("approvalView", "verification", false) {
		for _, key := range keys {
			if fields.Matrix.Allows("approvalView", key, false) {
				p.VerifiedAttachments = append(p.VerifiedAttachments, key)
			}
		}
	}
	return nil
}

// readingJobs 仅投影获准查看原件和比对字段的本项当代读数，换件后不显示旧结论。
func (x *VerifyWork) readingJobs(page EntryReviewPage) []per.PhotoRequest {
	var jobs []per.PhotoRequest
	for key, generation := range page.State.Generations {
		if page.Page.Cleared[key] != "" {
			continue
		}
		field, ok := verifyPhotoField(key)
		// 有效期是核验动作下的独立读权，资料矩阵沿用证件原件列。
		if !ok || !x.t.verifyFieldPermit(x.t.me, key, verifyItemPurpose(key), "VERIFY") {
			continue
		}
		// 同一授权须覆盖照片及关联来源，包括卡面持卡人依赖的姓名。
		if !x.t.photoGrant(fieldStep{state: "VERIFY", action: "verify", writes: []string{"verification"}}, photoSources(field)) {
			continue
		}
		j, err := data.CurrentReadingPhoto(x.Doc, field, page.State.Start)
		if err == nil && j.Generation == generation && slices.ContainsFunc(page.Files, func(f per.Original) bool {
			return f.ID == j.Asset && f.Edition == j.Edition
		}) {
			jobs = append(jobs, j)
		}
	}
	return jobs
}
