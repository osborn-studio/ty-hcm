// 本人入口复用正式材料密钥和登记仓储，所有身份与版本均在调用方事务内复核。
package service

import (
	"context"
	"errors"
	"strconv"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/per"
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
	if e.Form.Stage == "CANCELLED" || e.Form.Stage == "TERMINATED" || action == "STATUS" {
		return f, nil
	}
	store, err := p.store(e.Row.TenantID)
	if err != nil {
		return EntryFacts{}, err
	}
	if f.Plan, err = e.Plan(ctx, tx); err != nil {
		return EntryFacts{}, err
	}
	if f.Values, err = e.Values(ctx, tx, store); err != nil {
		return EntryFacts{}, err
	}
	if f.Reasons, err = e.Reasons(ctx, tx, store); err != nil {
		return EntryFacts{}, err
	}
	if f.Offer, err = offerOf(ctx, tx, e, store); err != nil {
		return EntryFacts{}, err
	}
	if f.ArrivalState, err = e.ArrivalFact(ctx, tx); err != nil {
		return EntryFacts{}, err
	}
	if f.AnswerState, err = e.ProxyAnswer(ctx, tx); err != nil {
		return EntryFacts{}, err
	}
	stage, err := responseStage(ctx, tx, e)
	if err != nil {
		return EntryFacts{}, err
	}
	f.CanRespond = e.Form.Mode == "PROXY" && (EntryVerification{Stage: stage, Mode: e.Form.Mode}).responseOpen()
	if f.Region, err = selfRegion(ctx, tx, k.User); err != nil {
		return EntryFacts{}, err
	}
	if f.Staff, err = selfStaff(ctx, tx, e); err != nil {
		return EntryFacts{}, err
	}
	return f, nil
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
	e, err := data.LoadSelfEntry(ctx, tx, k, time.Now().UTC())
	if err != nil {
		return err
	}
	if e.Form.Target != edit.Target {
		return roles.ErrConflict
	}
	store, err := p.store(e.Row.TenantID)
	if err != nil {
		return err
	}
	code := selfSaveCommand
	if edit.Submit {
		code = selfSubmitCommand
	}
	cmd, err := selfCommandRow(ctx, tx, e, code, edit.Request)
	if err != nil {
		return err
	}
	if edit.Submit {
		return e.Declare(ctx, tx, store, cmd.ID, edit.Confirm)
	}
	changes := map[string]string{}
	for _, key := range edit.Mask {
		changes[key] = edit.Values[key]
	}
	return e.SaveValues(ctx, tx, store, cmd.ID, changes)
}

// selfCommandRow 暂存与声明共用已受理命令，缺失即视为未受理。
func selfCommandRow(ctx context.Context, tx *ent.Tx, e data.SelfEntry, code, request string) (*ent.HcmCommand, error) {
	row, err := tx.HcmCommand.Query().Where(hcmcommand.TenantID(e.Row.TenantID), hcmcommand.BookID(e.Row.BookID),
		hcmcommand.ActorKey(e.Subject()), hcmcommand.ActionCode(code), hcmcommand.RequestKey(request)).Only(ctx)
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

// selfStaff 只有已办成的单据展示实发工号。
func selfStaff(ctx context.Context, tx *ent.Tx, e data.SelfEntry) (string, error) {
	if e.Form.Stage != "COMPLETED" || e.Row.PersonID == nil {
		return "", nil
	}
	row, err := tx.HcmPerPerson.Query().Where(person.ID(*e.Row.PersonID), person.TenantID(e.Row.TenantID)).
		Select(person.FieldPersonNo).Only(ctx)
	if err != nil {
		return "", err
	}
	return row.PersonNo, nil
}

// SelfProfileRules 使用账号所在属地的号码规则，未配置证件类型一律拒绝。
type SelfProfileRules struct{}

// PhoneAllowed 只接受已配置区号的数字号码。
func (SelfProfileRules) PhoneAllowed(region, local string) bool {
	return region != "" && per.ProfileDigits(region) && per.ProfileDigits(local) && len(local) >= 4 && len(local) <= 15
}

// DocumentAllowed 非身份证类型缺少正式规则登记时拒绝保存。
func (SelfProfileRules) DocumentAllowed(string, string) bool { return false }

// SelfResponsePort 本人确认或报错复用同一命令事务和代录证据。
type SelfResponsePort struct {
	Materials func(int64) data.SecretRepo // 按企业取独立密钥
}

// LoadResponse 只有本单当前版本可被本人回应，代录须有本版记录。
func (p SelfResponsePort) LoadResponse(ctx context.Context, tx *ent.Tx, k identity.EntryScope, target data.FormTarget) (EntryVerification, error) {
	e, err := data.LoadSelfEntry(ctx, tx, k, time.Now().UTC())
	if err != nil {
		return EntryVerification{}, err
	}
	if e.Form.Target != target {
		return EntryVerification{}, errSelfVersion
	}
	stage, err := responseStage(ctx, tx, e)
	if err != nil {
		return EntryVerification{}, err
	}
	v := EntryVerification{Stage: stage, Mode: e.Form.Mode, Version: e.Row.Version,
		Registration: e.Form.Content.Fields["registration"].Ref > 0, Materials: e.Form.Content.Fields["materials"].Ref > 0}
	if e.Row.FillMode != "PROXY" {
		return v, nil
	}
	record, err := e.ProxyRecord(ctx, tx)
	if err != nil {
		// 资料改版或缺少当版代录记录时视为未确认，由本人重新核对。
		if errors.Is(err, flow.ErrConflict) {
			return v, nil
		}
		return EntryVerification{}, err
	}
	switch record.Response {
	case "DISPUTED":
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
	e, err := data.LoadSelfEntry(ctx, tx, k, time.Now().UTC())
	if err != nil {
		return err
	}
	if e.Form.Target != c.Target {
		return errSelfVersion
	}
	store, err := (SelfPortImpl{Materials: p.Materials}).store(e.Row.TenantID)
	if err != nil {
		return err
	}
	code := selfConfirmCommand
	if c.Action == "DISPUTE" {
		code = selfDisputeCommand
	}
	cmd, err := selfCommandRow(ctx, tx, e, code, c.Request)
	if err != nil {
		return err
	}
	return e.SaveAnswer(ctx, tx, store, cmd.ID, c.Action, c.Reason, c.State.Answer.Keys)
}

// selfFailure 未装配正式密钥的本人入口一律停办。
type selfFailure struct{}

// Error 不携带任何请求值。
func (selfFailure) Error() string { return "本人资料服务暂不可用" }

// errSelfUnavailable 映射为 503，不降级为可见或可写。
func errSelfUnavailable() error { return selfFailure{} }
