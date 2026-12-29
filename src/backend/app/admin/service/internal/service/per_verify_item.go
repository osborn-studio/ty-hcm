// 逐项核验按本单当前经办和核验职责处理，照片凭据取自本次 VERIFY 展示记录。
package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// entryReviewFields 逐项退回后本人或代录可处理的受控字段，不包含只读安排。
func entryReviewFields() []string {
	return []string{"name", "phone", "identity.kind", "identity.number", "identity.photo", "bank.name", "bank.number", "bank.photo", "registration", "materials"}
}

// itemInput 逐项核验经原始输入校验后的稳定参数。
type itemInput struct {
	target         directory.VerifyTarget // 页面版本
	item           string                 // 核验项目
	requestID      string                 // 请求号
	readKey        string                 // 本次查看凭据
	note           string                 // 已规范化说明
	generation     int32                  // 页面代次
	pass           bool                   // 通过或退回
	verified       bool                   // 已人工对照
	otherOwner     bool                   // 已确认他人卡
	expired        *bool                  // 有效期项须显式选择是否已过期
	ownerConfirmed bool                   // 已向本人核实无印名卡
}

// verifyEntryItem 先核页面版本与原始输入，再在统一锁内重验身份和凭据。
func (s *Platform) verifyEntryItem(ctx context.Context, q *api.EntryItemVerifyRequest) (*api.EntryVerifyReceipt, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.EntryVerifyReceipt, error) {
		if q.GetRetryRecognition() {
			return s.retryEntryReading(ctx, w, q)
		}
		if len(q.GetReturns()) > 0 {
			return s.returnItems(ctx, w, q)
		}
		return s.runVerifyItem(ctx, w, q)
	})
}

// runVerifyItem 在审批事务包装内校验输入、取得仓储并进入统一锁。
func (s *Platform) runVerifyItem(ctx context.Context, w directory.Workflow, q *api.EntryItemVerifyRequest) (*api.EntryVerifyReceipt, error) {
	// 入口只读取已校验的稳定参数，不把原始请求传给数据层。
	in, err := parseItemInput(q)
	if err != nil {
		return nil, err
	}
	a, err := entryOriginals(w)
	if err != nil {
		return nil, err
	}
	return s.submitItem(ctx, w, a, in)
}

// submitItem 使用同一份登录授权构造核验摘要、进入锁并回读本次受理。
func (s *Platform) submitItem(ctx context.Context, w directory.Workflow, a directory.EntryOriginalAccess, in itemInput) (*api.EntryVerifyReceipt, error) {
	summary, err := verifyItemSummary(in, a.Store.Keys)
	if err != nil {
		return nil, roles.ErrConflict
	}
	cmd := directory.VerifyCommand{Target: in.target, Kind: "verify", Request: in.requestID, Summary: summary, LegacySummary: legacyItemSummary(in)}
	var out *api.EntryVerifyReceipt
	// 统一锁内重验身份、权限、页面版本和凭据来源。
	err = w.VerifyEntry(ctx, cmd, func(ctx context.Context, tx *ent.Tx, work *directory.VerifyWork) error {
		run := itemApply{ctx: ctx, tx: tx, work: work, access: a, in: in}
		receipt, err := s.applyEntryItem(run)
		if err == nil {
			out = receipt
		}
		return err
	})
	return out, err
}

// parseItemInput 先校验目标、项目、代次、请求号和说明格式。
func parseItemInput(q *api.EntryItemVerifyRequest) (itemInput, error) {
	target, err := directory.ParseVerifyTarget(q.GetTarget())
	if err != nil || target.Case <= 0 || q.GetItem() == "" || q.GetGeneration() <= 0 || q.GetRequestId() == "" {
		return itemInput{}, roles.ErrInvalid
	}
	// 说明为空可以用于普通通过，非空必须符合受控文本规范。
	note, ok := "", true
	if q.GetExplanation() != "" {
		note, ok = per.ProfileText(q.GetExplanation(), 500)
	}
	if !ok || q.GetReadKey() != "" && !viewKey(q.GetReadKey()) {
		return itemInput{}, roles.ErrInvalid
	}
	return itemInput{target: target, item: q.GetItem(), requestID: q.GetRequestId(), readKey: q.GetReadKey(), note: note,
		generation: q.GetGeneration(), pass: q.GetPass(), verified: q.GetVerified(),
		otherOwner: q.GetOtherOwner(), ownerConfirmed: q.GetOwnerConfirmed(), expired: q.Expired}, nil
}

// verifyItemSummary 同请求号下业务字段必须完全一致，重试才能回读原受理。
func verifyItemSummary(in itemInput, keys *data.SecretKeys) (string, error) {
	raw, _ := json.Marshal([]any{in.target.Case, in.target.Revision, in.target.Version, in.target.Epoch, in.item, in.generation,
		in.pass, in.verified, in.readKey, in.note, in.otherOwner, in.ownerConfirmed, in.expired})
	defer clear(raw)
	return keys.EntryDecisionDigest(raw)
}

// legacyItemSummary 固定升级前的字段顺序和普通摘要编码，供回读已按该编码受理的原命令，不用于新受理。
func legacyItemSummary(in itemInput) string {
	raw, _ := json.Marshal([]any{in.target.Case, in.target.Revision, in.target.Version, in.target.Epoch, in.item, in.generation,
		in.pass, in.verified, in.readKey, in.note, in.otherOwner, in.ownerConfirmed})
	defer clear(raw)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// itemApply 一次逐项核验的锁内上下文，依赖由调用方传入。
type itemApply struct {
	photoState string                        // 本项是否采用识别读数
	ctx        context.Context               // 锁内上下文
	tx         *ent.Tx                       // 同一业务事务
	work       *directory.VerifyWork         // 已核原单与经办
	access     directory.EntryOriginalAccess // 原件仓储
	in         itemInput                     // 已校验输入
}

// applyEntryItem 只允许本单当前经办核验，并复用同一套逐项判断及写入。
func (s *Platform) applyEntryItem(run itemApply) (*api.EntryVerifyReceipt, error) {
	if !run.currentHandler() {
		return nil, roles.ErrForbidden
	}
	rights, err := run.rights()
	if err != nil {
		return nil, err
	}
	state, err := run.work.ReadVerifyState(run.ctx)
	if err != nil {
		return nil, err
	}
	// 同请求号重放直接回读当前页面版本，不再核验新凭据。
	if run.work.Prior {
		return entryVerifyReceipt(state), nil
	}
	// 先按人工规则核项目，再写命令、凭据和结论。
	actor := itemReviewActor(rights)
	if err = run.check(actor, state); err != nil {
		return nil, err
	}
	return run.persist(rights, state)
}

// currentHandler 核验阶段只限当前经办，不能由同店其他核验人代核。
func (run itemApply) currentHandler() bool {
	if run.work == nil || run.work.Doc == nil {
		return false
	}
	d, a := run.work.Doc, run.work.Actor
	return d.Kind == "ENTRY" && d.OwnerMember > 0 && d.OwnerBindingID > 0 &&
		int64(a.MemberID) == d.OwnerMember && a.BindingID == d.OwnerBindingID
}

// rights 当前核验的实际身份和独立权限，由锁内矩阵重建。
func (run itemApply) rights() (directory.VerifyRights, error) {
	rights, err := run.work.Rights(run.in.item)
	if err != nil || !rights.Handle || !rights.Field {
		return directory.VerifyRights{}, roles.ErrForbidden
	}
	return rights, nil
}

// check 校验凭据类型并复用既有逐项判断，识别只作人工核对的提示。
func (run *itemApply) check(actor ReviewActor, state directory.VerifyState) error {
	if !run.inputValid() {
		return roles.ErrInvalid
	}
	rule := entryRuleFromState(state, actor)
	p := run.itemCheck(actor)
	// 本人稿可对沿用项发起定向补交，仍须按当版复核权限、代次和凭据。
	if !p.Pass && state.Mode == "SELF" && conclusionOf(state, p.Field).Carried {
		delete(rule.Results, p.Field)
	}
	reading, err := run.recognition()
	if err != nil {
		return err
	}
	// 记录读数来源用于区分人工核对和已完成比对。
	p.Recognition = reading
	if _, ok := directory.VerifyPhotoField(run.in.item); ok {
		run.photoState = "READ"
		if manualRecognition(reading) {
			run.photoState = "MANUAL"
		}
	}
	return rule.Check(actor, p)
}

// inputValid 手机只带说明，材料按有无原件区分查看凭据或密封说明。
func (run itemApply) inputValid() bool {
	if run.in.item != "identity.expiry" && run.in.expired != nil {
		return false
	}
	switch run.in.item {
	case "identity.expiry":
		return run.in.readKey != "" && (!run.in.pass || run.in.expired != nil)
	case "phone":
		return run.in.note != "" && run.in.readKey == ""
	case "bank.holder":
		// 持卡人通过必须向本人核实无印名并写明核实方式，退回仍须逐项说明。
		return run.in.readKey != "" && (!run.in.pass || run.in.ownerConfirmed && run.in.note != "")
	case "registration", "materials":
		if _, ok := data.EntryFieldOriginal(run.work.Doc, run.in.item); ok {
			return run.in.readKey != ""
		}
		return run.in.readKey == "" && run.in.note != "" && data.EntryMaterialNote(run.work.Doc, run.in.item)
	}
	return run.in.readKey != ""
}

// itemCheck 把已验证输入映射为规则层的项核验凭据。
func (run itemApply) itemCheck(actor ReviewActor) ItemCheck {
	return ItemCheck{Field: run.in.item, Generation: run.in.generation, SeenBy: actor.Stamp(), Proof: 1, At: run.work.Now,
		ExpiredChoice: run.in.expired, Verified: run.in.verified, Pass: run.in.pass, Explanation: run.in.note,
		OtherOwner: run.in.otherOwner, OwnerConfirmed: run.in.ownerConfirmed}
}

// persist 在同一事务先建命令再密封说明和写结论，最后记录审计事件。
func (run itemApply) persist(rights directory.VerifyRights, state directory.VerifyState) (*api.EntryVerifyReceipt, error) {
	before := run.work.Doc.Version
	cmd, err := run.work.StartCommand()
	if err != nil {
		return nil, err
	}
	decision, err := run.decision(state, cmd.ID)
	if err != nil {
		return nil, err
	}
	// 逐项结论与命令、凭据、审计同事务提交。
	review := run.review(rights, decision, cmd.ID)
	if err = data.RecordEntryReview(run.ctx, run.tx, review); err != nil {
		return nil, err
	}
	return run.finish(cmd, before, decision)
}

// decision 按项目来源生成凭据引用：手机密封说明，其余回查本次展示记录。
func (run itemApply) decision(state directory.VerifyState, command int64) (data.EntryItemDecision, error) {
	d := data.EntryItemDecision{PhotoState: run.photoState, Expired: run.in.expired, Key: run.in.item, Generation: run.in.generation, Pass: run.in.pass}
	if run.in.item == "phone" {
		return run.phoneDecision(d, command)
	}
	// 没有原件的登记表或材料与电话核实一样只留密封说明。
	if run.materialWithoutFile() {
		return run.noteDecision(d, command)
	}
	// 有原件的材料和其他项目先密封例外说明，再按本次查看记录取凭据。
	if err := run.sealNote(&d, command); err != nil {
		return d, err
	}
	proof, err := run.resolveProof(state)
	if err != nil {
		return d, err
	}
	d.Proof, d.ProofKind, d.Asset, d.Edition, d.SourceKey, d.Basis = proof.id, "VIEW", proof.asset, proof.edition, proof.source, proof.basis
	return d, nil
}

// materialWithoutFile 登记表和其他材料只在没有当前原件时走密封说明。
func (run itemApply) materialWithoutFile() bool {
	if run.in.item != "registration" && run.in.item != "materials" {
		return false
	}
	return data.EntryMaterialNote(run.work.Doc, run.in.item)
}

// noteDecision 无原件材料项按电话核实方式密封本次人工依据。
func (run itemApply) noteDecision(d data.EntryItemDecision, command int64) (data.EntryItemDecision, error) {
	if run.in.note == "" || run.in.readKey != "" {
		return d, roles.ErrInvalid
	}
	ref, err := data.SealEntryReviewNote(run.ctx, run.tx, data.EntryReviewNote{Store: run.access.Store, Doc: run.work.Doc, Command: command, Item: run.in.item, Note: run.in.note})
	if err != nil {
		return d, roles.ErrConflict
	}
	d.Proof, d.Reason, d.ProofKind = ref, ref, "NOTE"
	return d, nil
}

// phoneDecision 手机号只认本命令密封的电话核实说明。
func (run itemApply) phoneDecision(d data.EntryItemDecision, command int64) (data.EntryItemDecision, error) {
	if run.in.readKey != "" {
		return d, roles.ErrInvalid
	}
	ref, err := data.SealEntryReviewNote(run.ctx, run.tx, data.EntryReviewNote{Store: run.access.Store, Doc: run.work.Doc, Command: command, Item: run.in.item, Note: run.in.note})
	if err != nil {
		return d, roles.ErrConflict
	}
	d.Proof, d.Reason, d.ProofKind = ref, ref, "PHONE"
	return d, nil
}

// sealNote 非空说明写入受控密文，结果只保留引用。
func (run itemApply) sealNote(d *data.EntryItemDecision, command int64) error {
	if run.in.note == "" {
		return nil
	}
	ref, err := data.SealEntryReviewNote(run.ctx, run.tx, data.EntryReviewNote{Store: run.access.Store, Doc: run.work.Doc, Command: command, Item: run.in.item, Note: run.in.note})
	if err != nil {
		return roles.ErrConflict
	}
	d.Reason = ref
	return nil
}

// review 按当前原单、经办和本项决定组装结论命令。
func (run itemApply) review(rights directory.VerifyRights, decision data.EntryItemDecision, command int64) data.EntryReviewCommand {
	d := run.work.Doc
	return data.EntryReviewCommand{Tenant: d.TenantID, Book: d.BookID, Member: rights.Member, Binding: rights.Binding,
		Actor: rights.Actor, OwnerEpoch: d.OwnerEpoch, Target: data.FormTarget{Case: d.CaseID, Revision: d.RevisionID, Version: d.Version, Epoch: d.FillEpoch},
		Command: command, At: run.work.Now, Digest: run.work.Request.Digest, Action: "CHECK", Permitted: entryReviewFields(),
		Items: []data.EntryItemDecision{decision}}
}

// finish 回读最新页面版本并写入审计事件，回执只含受控摘要。
func (run itemApply) finish(cmd *ent.HcmCommand, before int64, decision data.EntryItemDecision) (*api.EntryVerifyReceipt, error) {
	fresh, err := run.tx.HcmPerDocket.Get(run.ctx, run.work.Doc.ID)
	if err != nil {
		return nil, roles.ErrConflict
	}
	run.work.Doc = fresh
	next, err := run.work.ReadVerifyState(run.ctx)
	if err != nil {
		return nil, err
	}
	receipt := map[string]string{"item": decision.Key, "pass": strconv.FormatBool(decision.Pass)}
	if err = run.work.Audit(cmd, before, fresh.Version, receipt); err != nil {
		return nil, err
	}
	return entryVerifyReceipt(next), nil
}

// itemReviewActor 本次核验的实际身份和独立权限，由锁内矩阵重建。
func itemReviewActor(r directory.VerifyRights) ReviewActor {
	return ReviewActor{Member: r.Member, Binding: r.Binding, Epoch: r.Epoch, Actor: r.Actor, Authority: r.Authority,
		Handle: r.Handle, Original: r.Original, Card: r.Card, Meet: r.Meet}
}

// entryRuleFromState 复用既有逐项判定字段，只补当前授权摘要和已落库结论。
func entryRuleFromState(state directory.VerifyState, actor ReviewActor) EntryVerification {
	v := EntryVerification{LoginUnavailable: state.LoginUnavailable, Stage: state.Stage, Mode: state.Mode, Start: state.Start,
		Version: state.Version, Owner: actor.Stamp(), Registration: state.Registration, Materials: state.Materials,
		DuplicateClear: state.DuplicateClear, Generations: state.Generations, Results: map[string]ItemResult{}}
	// 未存到期日，逐项核验只采信本次明确选择。
	for _, r := range state.Results {
		if r.Generation != state.Generations[r.Item] {
			continue
		}
		v.Results[r.Item] = ItemResult{ItemCheck: ItemCheck{Field: r.Item, Generation: r.Generation, Proof: r.Proof, At: r.At,
			Pass: r.Pass, Verified: r.Pass, SeenBy: reviewStamp(r, actor)}, Manual: true}
	}
	return v
}

// reviewStamp 已落库结论沿用原核看人，授权摘要按当前同一核验动作补齐。
func reviewStamp(r directory.VerifyConclusion, actor ReviewActor) ReviewStamp {
	return ReviewStamp{Member: r.Member, Binding: r.Binding, Epoch: actor.Epoch, Actor: r.Actor, Principal: r.Principal, Authority: actor.Authority}
}

// entryVerifyReceipt 写入后只回读页面版本、步骤、方式和本人确认状态。
func entryVerifyReceipt(state directory.VerifyState) *api.EntryVerifyReceipt {
	return &api.EntryVerifyReceipt{Target: verifyTargetView(state), Stage: state.Stage, Mode: state.Mode, Confirmation: confirmationLabel(state)}
}

// itemProof 本次展示记录及对应原件版本。
type itemProof struct {
	id      int64  // HcmPerViewLog 展示记录
	asset   int64  // 原件
	edition int64  // 原件版本
	source  string // 正式闸门识别的照片来源
	basis   string // 照片当前依据摘要
}

// resolveProof 照片派生项按当前字段版本取原件，再回查本次展示记录。
func (run itemApply) resolveProof(state directory.VerifyState) (itemProof, error) {
	route := itemViewRoute(run.work, run.access)
	if field, ok := directory.VerifyPhotoField(run.in.item); ok {
		return run.mappedProof(route, field, state)
	}
	// 登记表和其他材料按当前字段引用的原件版本回查展示记录。
	if run.in.item == "registration" || run.in.item == "materials" {
		return run.fieldProof(route)
	}
	return run.photoProof(route)
}

// fieldProof 材料项只认当前字段指向的原件和本次展示记录。
func (run itemApply) fieldProof(route per.ViewRoute) (itemProof, error) {
	file, ok := data.EntryFieldOriginal(run.work.Doc, run.in.item)
	if !ok {
		return itemProof{}, roles.ErrConflict
	}
	id, err := run.access.Proof(run.ctx, run.tx, per.ViewRequest{Route: route, Asset: file.ID, Edition: file.Edition}, run.in.readKey)
	if err != nil {
		return itemProof{id: id}, err
	}
	return itemProof{id: id, asset: file.ID, edition: file.Edition, source: fmt.Sprintf("ASSET/%d/%d", file.ID, file.Edition)}, nil
}

// mappedProof 照片对照字段按当前比对代次和原件版本回查。
func (run itemApply) mappedProof(route per.ViewRoute, field per.PhotoField, state directory.VerifyState) (itemProof, error) {
	day := run.work.Doc.EffectiveOn.Format(time.DateOnly)
	j, err := data.CurrentPhoto(run.work.Doc, field, day, "MANUAL")
	if err != nil || int32(j.Generation) != state.Generations[run.in.item] {
		return itemProof{}, roles.ErrConflict
	}
	id, err := run.access.Proof(run.ctx, run.tx, per.ViewRequest{Route: route, Asset: j.Asset, Edition: j.Edition}, run.in.readKey)
	if err != nil {
		return itemProof{id: id}, err
	}
	return itemProof{id: id, asset: j.Asset, edition: j.Edition, source: fmt.Sprintf("ASSET/%d/%d", j.Asset, j.Edition), basis: j.Basis}, nil
}

// photoProof 整件全部页面均须有当前展示，操作凭据指向其中已核的一页。
func (run itemApply) photoProof(route per.ViewRoute) (itemProof, error) {
	set, err := data.EntryPhotoSet(run.work.Doc, run.in.item)
	if err != nil {
		return itemProof{}, roles.ErrConflict
	}
	row, err := run.access.Repo().EntryPhotoProof(run.ctx, run.tx, route, data.EntryPhotoCheck{Set: set, Key: run.in.readKey})
	if err != nil {
		return itemProof{}, roles.ErrConflict
	}
	for _, file := range set.Files {
		if file.ID == *row.AssetID {
			return itemProof{id: row.ID, asset: file.ID, edition: file.Edition, source: fmt.Sprintf("ASSET/%d/%d", file.ID, file.Edition), basis: data.EntryPhotoBasis(set)}, nil
		}
	}
	return itemProof{}, roles.ErrConflict
}

// itemViewRoute 重建当前经办的 VERIFY 查看定位，不携带领取页面的任务或池行。
func itemViewRoute(work *directory.VerifyWork, a directory.EntryOriginalAccess) per.ViewRoute {
	actor, d := a.Workflow.Editor.Actor, work.Doc
	return per.ViewRoute{Tenant: d.TenantID, Book: d.BookID, User: int64(actor.UserID), Binding: work.Actor.BindingID,
		Case: d.CaseID, Revision: d.RevisionID, OwnerEpoch: d.OwnerEpoch, Purpose: "VERIFY"}
}
