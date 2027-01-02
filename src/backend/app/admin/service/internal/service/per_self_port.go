// 本人入口复用正式材料密钥和登记仓储，所有身份与版本均在调用方事务内复核。
package service

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"

	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// 本人入口固定的受理动作名，命令索引按动作区分。
const (
	selfSaveCommand    = "PER_SELF_SAVE"    // 本人暂存
	selfSubmitCommand  = "PER_ENTRY_SUBMIT" // 本人声明送审
	selfAssetCommand   = "PER_ASSET"        // 原件上传
	selfConfirmCommand = "PER_PROXY_CONFIRM"
	selfDisputeCommand = "PER_PROXY_DISPUTE"
)

// SelfPortImpl 只由已装配企业密钥的正式服务创建。
type SelfPortImpl struct {
	Materials func(int64) data.SecretRepo // 按企业取独立密钥
}

// store 缺正式材料用途时直接停办，不退回明文或测试替身。
func (p SelfPortImpl) store(tenant int64) (data.SecretRepo, error) {
	if p.Materials == nil {
		return data.SecretRepo{}, errSelfUnavailable()
	}
	s := p.Materials(tenant)
	if s.DB == nil || s.Keys == nil {
		return data.SecretRepo{}, errSelfUnavailable()
	}
	return s, nil
}

// LoadSelf 状态目的只读进度，其余动作装载本人可见字段和安排。
func (p SelfPortImpl) LoadSelf(ctx context.Context, tx *ent.Tx, k identity.EntryScope, action string) (EntryFacts, error) {
	e, err := data.LoadSelfEntry(ctx, tx, k, time.Now().UTC())
	if err != nil {
		return EntryFacts{}, err
	}
	f := EntryFacts{Form: e.Form}
	if e.Form.NeedsRetake() {
		if action != "STATUS" {
			return EntryFacts{}, errSelfVersion
		}
		if f.Reauthenticate, err = e.StartRetake(ctx, tx); err != nil || f.Reauthenticate {
			return f, err
		}
		// 停权时已经结束过登录，直接按刚列出的补交项重新读取。
		return p.LoadSelf(ctx, tx, k, action)
	}
	load := selfFactsLoad{port: p, ctx: ctx, tx: tx, k: k, entry: e}
	return load.project(f, action)
}

// project 办成、终止与取消只读取各自允许的进度。
func (load selfFactsLoad) project(f EntryFacts, action string) (EntryFacts, error) {
	e, ctx, tx := load.entry, load.ctx, load.tx
	var err error
	if e.Form.Stage == "APPLIED" || e.Form.Stage == "COMPLETED" {
		f.Form.Stage = "COMPLETED"
		f.Staff, err = e.IssuedStaff(ctx, tx)
		if err == nil && action == "DETAIL" {
			err = load.completedPay(&f)
		}
		return f, err
	}
	// 终止提示只引用报到事实，不能在此解封其他字段。
	if e.Form.Stage == "TERMINATED" && action == "DETAIL" || e.Form.Stage == "CANCELLED" && action == "STATUS" {
		f.ArrivalState, err = e.ArrivalFact(ctx, tx)
		return f, err
	}
	if e.Form.Stage == "CANCELLED" || action == "STATUS" {
		return f, nil
	}
	return load.detail(f, action)
}

// completedPay 已入职单只交付本人的本次入职工资，不取后续异动或其他公司的待遇。
func (r selfFactsLoad) completedPay(f *EntryFacts) error {
	v, err := selfPolicy(r.ctx, r.tx, r.entry.Row)
	if err != nil || !v.Matrix.Allows("selfView", "salary", false) {
		return err
	}
	store, err := r.port.store(r.entry.Row.TenantID)
	if err != nil {
		return err
	}
	// 以本人已办完的安排为准取工资依据。
	a, err := offerOf(r.ctx, r.tx, r.entry, store)
	if err != nil {
		return err
	}
	if err = r.entry.LogDetail(r.ctx, r.tx, nil, nil); err != nil {
		return err
	}
	f.Offer.Amount, f.Offer.Currency, f.Offer.Unit = a.Amount, a.Currency, a.Unit
	return nil
}

// detail 只为对外详情登记查阅，内部校验不产生新的查看授准。
func (load selfFactsLoad) detail(f EntryFacts, action string) (EntryFacts, error) {
	e, ctx, tx := load.entry, load.ctx, load.tx
	var err error
	var cleared map[string]string
	if action == "DETAIL" {
		cleared, err = load.entry.ExcludeCleared(ctx, tx)
		if err != nil {
			return EntryFacts{}, err
		}
	}
	// 写入和重签仍以完整原稿为准。
	if err = load.fill(&f); err != nil {
		return EntryFacts{}, err
	}
	if action == "DETAIL" {
		if err = load.entryInfo(&f); err != nil {
			return EntryFacts{}, err
		}
		f.Page.Cleared = cleared
		err = e.LogDetail(ctx, tx, f.Values, f.Reasons)
	}
	return f, err
}

// selfFactsLoad 在同一锁内事务装配本人可见事实。
type selfFactsLoad struct {
	port  SelfPortImpl
	ctx   context.Context
	tx    *ent.Tx
	k     identity.EntryScope
	entry data.SelfEntry
}

// fill 按顺序补齐计划、字段、安排、报到和回应状态。
func (r selfFactsLoad) fill(f *EntryFacts) error {
	store, err := r.port.store(r.entry.Row.TenantID)
	if err != nil {
		return err
	}
	if err = r.planValues(store, f); err != nil {
		return err
	}
	if err = r.offerArrival(f); err != nil {
		return err
	}
	return r.responseStaff(f)
}

// planValues 读取当前计划、现值、原因和已核准安排。
func (r selfFactsLoad) planValues(store data.SecretRepo, f *EntryFacts) error {
	var err error
	// 计划差异由锁内共用资料现值与补交项计算。
	if f.Plan, err = r.entry.Plan(r.ctx, r.tx, store); err != nil {
		return err
	}
	if f.Values, err = r.entry.Values(r.ctx, r.tx, store); err != nil {
		return err
	}
	if f.Reasons, err = r.entry.Reasons(r.ctx, r.tx, store); err != nil {
		return err
	}
	f.Offer, err = offerOf(r.ctx, r.tx, r.entry, store)
	if err != nil {
		return err
	}
	return r.offerDates(f)
}

// offerDates 保留用工安排的原日期，按本单核准的业务日和试用期结束日决定当前日期。
func (r selfFactsLoad) offerDates(f *EntryFacts) error {
	var err error
	f.PreviousStart, f.Offer.Start, err = r.entry.EntryDates(r.ctx, r.tx, f.Offer.Start)
	if err != nil || f.Offer.ProbationEnd == "" {
		return err
	}
	// 改期时没有改试用期的，改期单里仍是原批准日。
	last, err := data.EntryPlanTrial(r.ctx, r.tx.Client(), r.entry.Row)
	if err == nil && last != "" {
		f.Offer.ProbationEnd = last
	}
	return err
}

// offerArrival 补报到事实与本人当前回应状态。
func (r selfFactsLoad) offerArrival(f *EntryFacts) error {
	var err error
	if f.ArrivalState, err = r.entry.ArrivalFact(r.ctx, r.tx); err != nil {
		return err
	}
	f.AnswerState, err = r.entry.ProxyAnswer(r.ctx, r.tx)
	return err
}

// responseStaff 补回应资格、手机属地与已办成实发工号。
func (r selfFactsLoad) responseStaff(f *EntryFacts) error {
	stage, err := responseStage(r.ctx, r.tx, r.entry)
	if err != nil {
		return err
	}
	// 代录确认只在当前步骤和原单模式下开放。
	if f.Reopened, err = perstore.ReopenedEntry(r.ctx, r.tx, r.entry.Row); err != nil {
		return err
	}
	f.CanRespond = (EntryVerification{Stage: stage, Mode: r.entry.Form.Mode, Reopened: f.Reopened}).responseOpen()
	if f.Region, err = selfRegion(r.ctx, r.tx, r.k.User); err != nil {
		return err
	}
	return nil
}

// offerOf 只投影本人安排，金额单位不在此拼接。
func offerOf(ctx context.Context, tx *ent.Tx, e data.SelfEntry, store data.SecretRepo) (per.EntryOffer, error) {
	v, err := e.Offer(ctx, tx, store)
	if err != nil {
		return per.EntryOffer{}, err
	}
	orgID, _ := strconv.ParseUint(v.Store, 10, 32)
	return per.EntryOffer{EntryTerms: per.EntryTerms{Company: v.Company, Store: uint32(orgID), Position: v.Position,
		Start: v.Start, Employment: v.Relation, ProbationEnd: v.TrialUntil, NoProbation: v.TrialUntil == "",
		Supervisor: v.Supervisor, Amount: v.PayAmount}, Department: v.Department, Worksite: v.Location,
		Currency: v.Currency, Unit: v.PayUnit}, nil
}

// CheckFiles 以当前原件集合判定缺件与同件声明。
func (p SelfPortImpl) CheckFiles(ctx context.Context, tx *ent.Tx, k identity.EntryScope, _ map[string]string) (EntryPhotos, error) {
	e, err := data.LoadSelfEntry(ctx, tx, k, time.Now().UTC())
	if err != nil {
		return EntryPhotos{}, err
	}
	v, err := e.Photos(ctx, tx)
	if err != nil {
		return EntryPhotos{}, err
	}
	return EntryPhotos{Front: v.Front, Back: v.Back, Both: v.Both, Page: v.Page, Card: v.Card}, nil
}

// RecordSelf 暂存只密封掩码项，声明时落本人真实性证据并切步。
func (p SelfPortImpl) RecordSelf(ctx context.Context, tx *ent.Tx, k identity.EntryScope, edit EntryEdit) error {
	e, err := selfRecordEntry(ctx, tx, k, edit.Target)
	if err != nil {
		return err
	}
	store, err := p.store(e.Row.TenantID)
	if err != nil {
		return err
	}
	cmd, err := selfRecordCommand(ctx, tx, e, edit)
	if err != nil {
		return err
	}
	// 暂存与声明共用同一受理命令和本单页面版本。
	write := data.SelfWriteContext{TX: tx, Store: store, Command: cmd.ID}
	if edit.Submit {
		return e.Declare(ctx, write, edit.Confirm, selfMasked(edit))
	}
	return e.SaveValues(ctx, write, selfMasked(edit))
}

// selfRecordEntry 重新读取本单并核对本次页面版本。
func selfRecordEntry(ctx context.Context, tx *ent.Tx, k identity.EntryScope, target data.FormTarget) (data.SelfEntry, error) {
	e, err := data.LoadSelfEntry(ctx, tx, k, time.Now().UTC())
	if err != nil {
		return data.SelfEntry{}, err
	}
	if e.Form.Target != target {
		return data.SelfEntry{}, roles.ErrConflict
	}
	return e, nil
}

// selfRecordCommand 定位本命令已登记的受理记录。
func selfRecordCommand(ctx context.Context, tx *ent.Tx, e data.SelfEntry, edit EntryEdit) (*ent.HcmCommand, error) {
	code := selfSaveCommand
	if edit.Submit {
		code = selfSubmitCommand
	}
	return selfCommandRow(ctx, tx, e, selfCommandKey{Code: code, Request: edit.Request})
}

// selfMasked 只取本次掩码声明的变更值，未点名项不接受页面输入。
func selfMasked(edit EntryEdit) map[string]string {
	changes := map[string]string{}
	for _, key := range edit.Mask {
		changes[key] = edit.Values[key]
	}
	return changes
}

// selfCommandRow 暂存、声明与回应共用已受理命令，缺失即视为未受理。
func selfCommandRow(ctx context.Context, tx *ent.Tx, e data.SelfEntry, key selfCommandKey) (*ent.HcmCommand, error) {
	row, err := tx.HcmCommand.Query().Where(hcmcommand.TenantID(e.Row.TenantID), hcmcommand.BookID(e.Row.BookID),
		hcmcommand.ActorKey(e.CommandActor()), hcmcommand.ActionCode(key.Code), hcmcommand.RequestKey(key.Request)).Only(ctx)
	if err != nil {
		if ent.IsNotFound(err) {
			return nil, roles.ErrConflict
		}
		return nil, err
	}
	return row, nil
}

// selfRegion 手机属地从账号登记读取。产品尚未提供账号属地登记，未配置时按大陆区号处理，
// 待属地登记接入后只保留登记值，此缺口已登记在交接文件。
func selfRegion(ctx context.Context, tx *ent.Tx, id uint32) (string, error) {
	row, err := tx.User.Query().Where(user.ID(id)).Select(user.FieldRegion).Only(ctx)
	if err != nil {
		return "", err
	}
	if row.Region == nil || *row.Region == "" {
		return "86", nil
	}
	return *row.Region, nil
}

// entryDocuments 居民身份证以外可选的证件类型，和入职填写页一致。
var entryDocuments = []string{"PASSPORT", "OTHER"}

// entryDocumentAllowed 本人填写和 HR 代录共用。护照和其他证件按需求只查长度和字符，真假由 HR 对照照片核验。
func entryDocumentAllowed(kind, number string) bool {
	return slices.Contains(entryDocuments, kind) && profileRules{}.DocumentAllowed(kind, number)
}

// SelfProfileRules 使用账号所在属地的号码规则，页面上没有的证件类型一律拒绝。
type SelfProfileRules struct {
	Documents func(kind, number string) bool // 另行批准的证件规则，没有就按通用文本规则。
}

// PhoneAllowed 只接受已配置区号的数字号码。
func (SelfProfileRules) PhoneAllowed(region, local string) bool {
	return region != "" && per.ProfileDigits(region) && per.ProfileDigits(local) && len(local) >= 4 && len(local) <= 15
}

// DocumentAllowed 有另行批准的规则就用它，否则用入职共用的规则。
func (r SelfProfileRules) DocumentAllowed(kind, number string) bool {
	if r.Documents != nil {
		return r.Documents(kind, number)
	}
	return entryDocumentAllowed(kind, number)
}

// SelfResponsePort 本人确认或报错复用同一命令事务和代录证据。
type SelfResponsePort struct {
	Materials func(int64) data.SecretRepo // 按企业取独立密钥
}

// LoadResponse 只有本单当前版本可被本人回应，代录须有本版记录。
func (p SelfResponsePort) LoadResponse(ctx context.Context, tx *ent.Tx, k identity.EntryScope, target data.FormTarget) (EntryVerification, error) {
	e, err := selfResponseEntry(ctx, tx, k, target)
	if err != nil {
		return EntryVerification{}, err
	}
	stage, err := responseStage(ctx, tx, e)
	if err != nil {
		return EntryVerification{}, err
	}
	// 代录回应与共用异议使用各自的本单证据。
	v := EntryVerification{Stage: stage, Mode: e.Form.Mode, Version: e.Row.Version,
		Registration: e.Form.Content.Fields["registration"].Ref > 0, Materials: e.Form.Content.Fields["materials"].Ref > 0}
	// 共用现值异议与代录意见分别读取。
	if v.Reopened, err = perstore.ReopenedEntry(ctx, tx, e.Row); err != nil {
		return EntryVerification{}, err
	}
	if e.Row.FillMode != "PROXY" && !v.Reopened {
		v.Answer.State, err = e.ProxyAnswer(ctx, tx)
		return v, err
	}
	return p.proxyVerification(ctx, tx, e, v)
}

// selfResponseEntry 读取当前版本，页面定位不符时要求重新读取。
func selfResponseEntry(ctx context.Context, tx *ent.Tx, k identity.EntryScope, target data.FormTarget) (data.SelfEntry, error) {
	e, err := data.LoadSelfEntry(ctx, tx, k, time.Now().UTC())
	if err != nil {
		return data.SelfEntry{}, err
	}
	if e.Form.Target != target {
		return data.SelfEntry{}, errSelfVersion
	}
	return e, nil
}

// proxyVerification 只按当前表单的受控代录结论映射本人回应状态。
func (p SelfResponsePort) proxyVerification(ctx context.Context, tx *ent.Tx, e data.SelfEntry, v EntryVerification) (EntryVerification, error) {
	record, err := e.ProxyRecord(ctx, tx)
	if err != nil {
		// 资料改版或缺少当版代录记录时视为未确认，由本人重新核对。
		if errors.Is(err, flow.ErrConflict) {
			return v, nil
		}
		return EntryVerification{}, err
	}
	switch record.Response {
	case "DISPUTED", "REOPEN":
		v.Answer.State = "CHECK"
	case "UPHELD", "CORRECTED":
		v.Answer.State = "ACCEPT"
	}
	return v, nil
}

// responseStage 把原单审批阶段换成核验层展示名，不改库存阶段。
func responseStage(ctx context.Context, tx *ent.Tx, e data.SelfEntry) (string, error) {
	switch e.Row.Stage {
	case "PENDING":
		return "APPROVING", nil
	case "BLOCKED":
		rev, err := tx.HcmRevision.Get(ctx, e.Row.RevisionID)
		if err != nil {
			return "", err
		}
		if rev.ApprovalState == "BLOCKED" {
			return "APPROVAL_BLOCKED", nil
		}
	}
	return e.Row.Stage, nil
}

// StoreResponse 说明只密封到本命令，确认与异议均追加到代录证据。
func (p SelfResponsePort) StoreResponse(ctx context.Context, tx *ent.Tx, k identity.EntryScope, c ResponseChange) error {
	e, err := selfResponseEntry(ctx, tx, k, c.Target)
	if err != nil {
		return err
	}
	store, err := SelfPortImpl(p).store(e.Row.TenantID)
	if err != nil {
		return err
	}
	code := selfConfirmCommand
	// 报错使用独立动作码，证据仍指向同一原修订。
	if c.Action == "DISPUTE" {
		code = selfDisputeCommand
	}
	cmd, err := selfCommandRow(ctx, tx, e, selfCommandKey{Code: code, Request: c.Request})
	if err != nil {
		return err
	}
	return e.SaveAnswer(ctx, data.SelfAnswerWrite{TX: tx, Store: store, Command: cmd.ID,
		Action: c.Action, Reason: c.Reason, Checked: c.State.Answer.Keys})
}

// selfFailure 未装配正式密钥的本人入口一律停办。
type selfFailure struct{}

// Error 不携带任何请求值。
func (selfFailure) Error() string { return "本人资料服务暂不可用" }

// errSelfUnavailable 映射为 503，不降级为可见或可写。
func errSelfUnavailable() error { return selfFailure{} }
