// 代录正式端口把核验现况、资料权限和原单命令接回既有判定与密封服务。
package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	asset "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// entryVerifyPort 仅在一次 VerifyEntry 事务内有效，不保存明文或跨请求复用。
type entryVerifyPort struct {
	access  directory.EntryOriginalAccess // 当面核对使用本次登录的原件仓储
	work    *directory.VerifyWork         // 当前已锁原单与授权
	store   data.SecretRepo               // 本企业密封、用途和期限
	command *ent.HcmCommand               // 本次统一受理命令
}

// entryProfileRules 代录时的号码规则。证件和本人填写用同一份。
type entryProfileRules struct{}

// PhoneAllowed 区号和本地号码都须为数字，完整长度由 ProfileService 复核。
func (entryProfileRules) PhoneAllowed(region, local string) bool {
	return region != "" && per.ProfileDigits(region) && per.ProfileDigits(local)
}

// DocumentAllowed 和本人填写的判断一致，页面上没有的证件类型照旧拒绝。
func (entryProfileRules) DocumentAllowed(kind, number string) bool {
	return per.EntryDocumentAllowed(kind, number)
}

// LockProxy 从主库装出代录判定所需的全部事实，不采信页面自报差异。
func (p *entryVerifyPort) LockProxy(ctx context.Context, tx *ent.Tx, target data.FormTarget) (ProxyScope, error) {
	if tx == nil || p.work == nil || p.work.Doc == nil || target != formTarget(p.work.Doc) {
		return ProxyScope{}, roles.ErrConflict
	}
	p.store.Session = p.work.Account
	state, err := p.work.ReadVerifyState(ctx)
	if err != nil {
		return ProxyScope{}, err
	}
	form, err := data.EntryFormForDocket(ctx, tx, p.work.Doc, p.work.Now)
	if err != nil {
		return ProxyScope{}, err
	}
	return p.scope(ctx, tx, form, state)
}

// formTarget 把原单版本转换为资料服务的统一目标。
func formTarget(d *ent.HcmPerDocket) data.FormTarget {
	return data.FormTarget{Case: d.CaseID, Revision: d.RevisionID, Version: d.Version, Epoch: d.FillEpoch}
}

// scope 继续装配共用资料计划、现值和逐项字段权限。
func (p *entryVerifyPort) scope(ctx context.Context, tx *ent.Tx, form data.EntryForm, st directory.VerifyState) (ProxyScope, error) {
	plan, err := p.currentPlan(ctx, tx, form)
	if err != nil {
		return ProxyScope{}, err
	}
	values, reason, err := p.values(ctx, tx, form)
	if err != nil {
		return ProxyScope{}, err
	}
	// 是否已有证据决定本次提交使用 START 或 EDIT。
	started, err := p.work.HasProxyEvidence(ctx)
	if err != nil {
		return ProxyScope{}, err
	}
	input := proxyFactsInput{form: form, state: st, plan: plan, values: values, reason: reason, started: started}
	return p.completeScope(input), nil
}

// proxyFactsInput 一次锁内装配所需的全部只读事实。
type proxyFactsInput struct {
	form    data.EntryForm        // 当版表单
	state   directory.VerifyState // 核验状态
	plan    perstore.EntryPlan    // 共用资料计划
	values  map[string]string     // 获权现值
	reason  ProxyReason           // 代录原因
	started bool                  // 已有代录证据
}

// plan 用同一资料装配器重算其他公司工作和恢复顺序。
func (p *entryVerifyPort) plan(ctx context.Context, tx *ent.Tx, form data.EntryForm, root int64) (perstore.EntryPlan, error) {
	operator := data.EntryOperator{Actor: p.work.Account, Binding: p.work.Actor.BindingID, Person: p.work.Actor.PersonKey, At: p.work.Now}
	check := data.EntryProfileCheck{Operator: operator, Revision: form.Target.Revision, Root: root}
	check.Materials = (data.EntryProfileMaterials{Store: p.store}).Read
	return check.LockedPlan(ctx, tx)
}

// values 只解封当前表单已有的普通字段，照片保留受控资产回执格式。
func (p *entryVerifyPort) values(ctx context.Context, tx *ent.Tx, form data.EntryForm) (map[string]string, ProxyReason, error) {
	keys := []string{"name", "phone", "identity.kind", "identity.number", "bank.name", "bank.number"}
	values := photoValues(form)
	// 共用现值只按获准字段读取，禁止把外单密文当成本单打开。
	q := data.EntryUnsealQuery{Docket: p.work.Doc, Form: form, Fields: keys, Allowed: p.permitted(keys)}
	plain, err := (data.EntryUnseal{Store: p.store}).CurrentValues(ctx, tx, q)
	if err != nil {
		return nil, ProxyReason{}, err
	}
	for key, value := range plain {
		values[key] = value
	}
	reason, err := p.reason(ctx, tx, form)
	return values, reason, err
}

// photoValues 将当前受控引用转换为与请求一致的资产回执文本。
func photoValues(form data.EntryForm) map[string]string {
	out := map[string]string{}
	c := form.Content
	if text := proxyIdentityReceipts(c); text != "" {
		out["identity.photo"] = text
	}
	if c.Card.ID > 0 && c.Card.Edition > 0 && c.Card.ID == c.Fields["bank.photo"].Ref {
		out["bank.photo"] = fmt.Sprintf("%d:%d", c.Card.ID, c.Card.Edition)
	}
	// 独立材料保留各自字段版。
	for _, key := range []string{"registration", "materials"} {
		v := form.Content.Fields[key]
		if v.Ref > 0 && v.Edition > 0 {
			out[key] = fmt.Sprintf("%d:%d", v.Ref, v.Edition)
		}
	}
	return out
}

// reason 代录原因只在本次经办有权读取时短暂解封，不进入日志。
func (p *entryVerifyPort) reason(ctx context.Context, tx *ent.Tx, form data.EntryForm) (ProxyReason, error) {
	if form.Content.Reason <= 0 {
		return ProxyReason{}, nil
	}
	q := data.EntryUnsealQuery{Docket: p.work.Doc, Form: form, Fields: []string{"proxy.reason"}, Allowed: []string{"proxy.reason"}}
	out, err := (data.EntryUnseal{Store: p.store}).Read(ctx, tx, q)
	if err != nil {
		return ProxyReason{}, err
	}
	var reason struct {
		Kind   string // 原因类别
		Detail string // 加密说明
	}
	err = json.Unmarshal([]byte(out["proxy.reason"]), &reason)
	return ProxyReason{Kind: reason.Kind, Detail: reason.Detail}, err
}

// completeScope 组合稳定授权摘要和每项真实字段权限。
func (p *entryVerifyPort) completeScope(in proxyFactsInput) ProxyScope {
	authority := fmt.Sprintf("%d:%d", p.work.Fields.Company, p.work.Fields.Store)
	review := verificationFromState(in.state, authority)
	if review.Answer.State == "CHECK" && len(in.state.Person.Reported) > 0 {
		review.resetAnswer(in.savedCorrections())
	}
	facts := EntryFacts{Form: in.form, Plan: in.plan, Values: in.values, Region: "86", Proxy: in.reason, ProxyStarted: in.started}
	actor := p.reviewActor(authority)
	allowed := in.form.Allowed
	// 交核后本人写掩码已收回，代录改错按当前经办授权重新计算。
	if in.form.Stage == "VERIFY" || in.form.Stage == "RETURNED" {
		allowed = per.EntryReviewFields(true, true)
	}
	return ProxyScope{Actor: actor, Facts: facts, Review: review, Permitted: p.permitted(allowed)}
}

// savedCorrections 先前暂存的实际修改按本人报错时的版本逐项核对。
func (in proxyFactsInput) savedCorrections() []string {
	var changed []string
	for key, version := range in.state.Person.Reported {
		if version > 0 && in.form.Content.Fields[key].ChangedEdition() > version {
			changed = append(changed, key)
		}
	}
	return changed
}

// reviewActor 经办、原件和整卡资格分别按同一资料矩阵复核。
func (p *entryVerifyPort) reviewActor(authority string) ReviewActor {
	a := p.work.Actor
	all := per.EntryReviewFields(false, false)
	_, original := p.work.FieldRight("proxyFill", all)
	_, card := p.work.FieldRight("proxyFill", []string{"bank.name", "bank.number", "bank.holder", "bank.photo"})
	_, meet := p.work.WitnessRight()
	// 到岗当面核对的完整授权同时覆盖证件与银行卡原件。
	if meet {
		original, card = true, true
	}
	return ReviewActor{Member: int64(a.MemberID), Binding: a.BindingID, Epoch: p.work.Doc.OwnerEpoch, Actor: a.PersonKey,
		Authority: authority, Handle: true, Original: original, Card: card, Meet: meet}
}

// permitted 可写项逐项经过字段矩阵，不能仅沿用发单时的旧掩码。
func (p *entryVerifyPort) permitted(fields []string) []string {
	out := make([]string, 0, len(fields))
	for _, key := range fields {
		if _, ok := p.work.FieldRight("proxyFill", []string{key}); ok {
			out = append(out, key)
		}
	}
	return out
}

// verificationFromState 将目录层事实映射为既有判定层输入，不复制权限规则。
func verificationFromState(st directory.VerifyState, authority string) EntryVerification {
	owner := verifyStamp(st.Owner, authority)
	answer := verifyAnswer(st, owner)
	results := make(map[string]ItemResult, len(st.Results))
	for _, row := range st.Results {
		seen := ReviewStamp{Member: row.Member, Binding: row.Binding, Epoch: st.Owner.Epoch, Actor: row.Actor, Principal: row.Principal, Authority: authority}
		check := ItemCheck{Field: row.Item, Generation: row.Generation, SeenBy: seen, Proof: row.Proof, At: row.At, Verified: true, Pass: row.Pass}
		results[row.Item] = ItemResult{ItemCheck: check, Manual: true}
	}
	return EntryVerification{Reopened: st.Reopened, Answer: answer, Meeting: verifyMeeting(st, owner), Stage: st.Stage, Mode: st.Mode, Start: st.Start,
		Version: st.Version, Owner: owner, Registration: st.Registration, Materials: st.Materials, DuplicateClear: st.DuplicateClear,
		Generations: st.Generations, Results: results}
}

// verifyStamp 办理人使用稳定的资料授权版摘要，请求号变化不会误废旧结论。
func verifyStamp(owner directory.VerifyOwner, authority string) ReviewStamp {
	return ReviewStamp{Member: owner.Member, Binding: owner.Binding, Epoch: owner.Epoch, Actor: owner.Actor, Principal: owner.Principal, Authority: authority}
}

// verifyAnswer 只还原当前版本的本人答复，历史确认不自动继承。
func verifyAnswer(st directory.VerifyState, owner ReviewStamp) EntryAnswer {
	answer := EntryAnswer{Accepted: st.Person.Accepted, Disputed: append([]string(nil), st.Person.Disputed...)}
	switch st.Person.Response {
	case "DISPUTED":
		answer.State, answer.Keys = "CHECK", append([]string(nil), st.Person.Disputed...)
	case "UPHELD", "CORRECTED":
		answer.State = "ACCEPT"
	case "REOPEN":
		answer.State = "REOPEN"
	}
	return answer
}

// verifyMeeting 当面记录只含核对人、版本和逐项代次。
func verifyMeeting(st directory.VerifyState, owner ReviewStamp) Meeting {
	if st.Person.Response != "WITNESSED" {
		return Meeting{}
	}
	return Meeting{By: owner, Proof: st.Person.Proof, Version: st.Version, Items: st.Person.WitnessItems}
}

// ProxyFiles 按上传回执批查真实资产，双证件件以逗号分隔两个回执。
func (p *entryVerifyPort) ProxyFiles(ctx context.Context, tx *ent.Tx, target data.FormTarget, values map[string]string) (EntryPhotos, error) {
	if err := p.checkPhotoReceipts(target, values); err != nil {
		return EntryPhotos{}, err
	}
	refs, err := proxyAssetRefs(values)
	if err != nil {
		return EntryPhotos{}, err
	}
	rows, err := p.assets(ctx, tx, refs)
	if err != nil {
		return EntryPhotos{}, err
	}
	return photoSet(refs, rows)
}

// proxyAssetRef 一项资产回执及请求方声明的所属字段。
type proxyAssetRef struct {
	field   string // identity.photo 或 bank.photo
	id      int64  // 资产编号
	edition int64  // 资产版本
}

// proxyAssetRefs 只解析本单允许的两类照片，材料和登记表由密封层另行复核。
func proxyAssetRefs(values map[string]string) ([]proxyAssetRef, error) {
	var out []proxyAssetRef
	for _, key := range []string{"identity.photo", "bank.photo"} {
		for _, raw := range strings.Split(values[key], ",") {
			if raw == "" {
				continue
			}
			id, edition, err := parseProxyAsset(raw)
			if err != nil {
				return nil, err
			}
			out = append(out, proxyAssetRef{field: key, id: id, edition: edition})
		}
	}
	return out, nil
}

// parseProxyAsset 上传回执必须是规范十进制的资产号与版本。
func parseProxyAsset(raw string) (int64, int64, error) {
	left, right, ok := strings.Cut(raw, ":")
	id, err1 := strconv.ParseInt(left, 10, 64)
	edition, err2 := strconv.ParseInt(right, 10, 64)
	if !ok || err1 != nil || err2 != nil || id <= 0 || edition <= 0 || fmt.Sprint(id) != left || fmt.Sprint(edition) != right {
		return 0, 0, roles.ErrInvalid
	}
	return id, edition, nil
}

// assets 一次批查并锁本企业资产，缺少或版本不符均拒绝。
func (p *entryVerifyPort) assets(ctx context.Context, tx *ent.Tx, refs []proxyAssetRef) (map[int64]*ent.HcmPerAsset, error) {
	ids := make([]int64, 0, len(refs))
	for _, ref := range refs {
		ids = append(ids, ref.id)
	}
	out := map[int64]*ent.HcmPerAsset{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.HcmPerAsset.Query().Where(asset.TenantID(p.work.Doc.TenantID), asset.IDIn(ids...), asset.SupersededAtIsNil()).ForUpdate().All(ctx)
	if err != nil || len(rows) != len(ids) {
		return nil, roles.ErrConflict
	}
	// 按主键索引，后续只核版本和槽位。
	for _, row := range rows {
		out[row.ID] = row
	}
	return out, nil
}

// photoSet 按真实槽位构造本人提交共用的原件组合。
func photoSet(refs []proxyAssetRef, rows map[int64]*ent.HcmPerAsset) (EntryPhotos, error) {
	var out EntryPhotos
	for _, ref := range refs {
		row := rows[ref.id]
		if row == nil || row.Edition != ref.edition {
			return out, roles.ErrConflict
		}
		if err := out.place(ref.field, row); err != nil {
			return out, err
		}
	}
	return out, nil
}

// place 证件双面、同件双面、其他资料页和卡照分别落位，禁止混用。
func (p *EntryPhotos) place(field string, row *ent.HcmPerAsset) error {
	if field == "bank.photo" {
		if row.Category != "BANK_CARD" || p.Card != 0 {
			return roles.ErrInvalid
		}
		p.Card = row.ID
		return nil
	}
	if field != "identity.photo" {
		return roles.ErrInvalid
	}
	return p.placeID(row)
}

// placeID 身份证按正反面归位，其他证件只收资料页。
func (p *EntryPhotos) placeID(row *ent.HcmPerAsset) error {
	switch row.Category {
	case "ID_FRONT":
		p.Front = row.ID
	case "ID_BACK":
		p.Back = row.ID
	case "ID_BOTH":
		p.Front, p.Both = row.ID, true
	default:
		if p.Page != 0 {
			return roles.ErrInvalid
		}
		p.Page = row.ID
	}
	return nil
}

// RecordProxy 先登记统一命令，再密封原因、写原单和追加代录证据，任一步失败整笔回滚。
func (p *entryVerifyPort) RecordProxy(ctx context.Context, tx *ent.Tx, scope ProxyScope, change ProxyChange) error {
	receipt := map[string]string{"stage": change.Review.Stage, "mode": change.Review.Mode, "confirmation": change.Review.ConfirmationLabel()}
	kind := "START"
	if change.Action != "PROXY_SUBMIT" {
		kind = "SAVE"
	} else if scope.Facts.ProxyStarted {
		kind = "EDIT"
	}
	cmd, err := p.work.RecordProxyAction(kind, p.work.Doc.Version, p.work.Doc.Version+1, receipt)
	if err != nil {
		return err
	}
	// 统一命令编号同时绑定密封、原单写入和证据追加。
	p.command = cmd
	q := p.reviewCommand(scope, change, cmd.ID)
	record := proxyRecord{scope: scope, change: change, command: q}
	if err = p.writeProxy(ctx, tx, record); err != nil {
		return err
	}
	return p.work.Refresh(ctx)
}

// proxyRecord 一次代录写操作所需的判定、变更和仓储命令。
type proxyRecord struct {
	scope   ProxyScope              // 锁内事实
	change  ProxyChange             // 已核变更
	command data.EntryReviewCommand // 仓储命令
}

// reviewCommand 从已核身份构造仓储命令，页面不能指定操作人、时间或代录原因。
func (p *entryVerifyPort) reviewCommand(scope ProxyScope, change ProxyChange, command int64) data.EntryReviewCommand {
	w := p.work
	return data.EntryReviewCommand{Checked: change.Edit.Confirm, Tenant: w.Doc.TenantID, Book: w.Doc.BookID,
		Member: int64(w.Actor.MemberID), Binding: w.Actor.BindingID, Actor: w.Actor.PersonKey, OwnerEpoch: w.Doc.OwnerEpoch,
		Target: scope.Facts.Form.Target, Command: command, At: w.Now, Digest: w.Request.Digest, Action: change.Action, Permitted: scope.Permitted, Unchanged: change.Unchanged}
}

// writeProxy 切换使用同一原单写入，保存交由代录密封服务完成。
func (p *entryVerifyPort) writeProxy(ctx context.Context, tx *ent.Tx, record proxyRecord) error {
	change, q := record.change, record.command
	if change.Action == "TO_PROXY" || change.Action == "TO_SELF" {
		return p.switchWriter(ctx, tx, record)
	}
	materials := data.ProxyMaterials{Store: p.store, Review: q}
	// 完整值只参与校验，密封仅限此次修改项，签署由仓储统一追加一次。
	if change.Edit.Submit && record.scope.Facts.ProxyStarted {
		ref, err := p.correction(ctx, tx, record)
		if err != nil {
			return err
		}
		materials.Correction = ref
		materials.Disputed = record.scope.Review.Answer.Disputed
	}
	return materials.Save(ctx, tx, selfMasked(change.Edit))
}

// switchWriter 切回本人不重新写入代录原因。
func (p *entryVerifyPort) switchWriter(ctx context.Context, tx *ent.Tx, record proxyRecord) error {
	change, q := record.change, record.command
	q.Matrix = p.work.Fields.Matrix
	if change.Action == "TO_PROXY" {
		ref, err := p.sealReason(ctx, tx, change.Reason)
		if err != nil {
			return err
		}
		q.Reason = ref
		return data.RecordEntryReview(ctx, tx, q)
	}
	return data.RecordEntryReview(ctx, tx, q)
}

// sealReason 代录原因只在本次命令内密封，明文不进入命令摘要和审计。
func (p *entryVerifyPort) sealReason(ctx context.Context, tx *ent.Tx, reason ProxyReason) (int64, error) {
	raw, err := json.Marshal(reason)
	if err != nil {
		return 0, err
	}
	defer clear(raw)
	return p.seal(ctx, tx, sealInput{item: "REASON", scope: "entry/proxy", raw: raw})
}

// sealInput 一次受限说明密封的类别、用途和短期原文。
type sealInput struct {
	item  string // 密文类别
	scope string // 独立用途
	raw   []byte `json:"-"` // 用后清理的原文
}

// seal 所有受限说明使用本单、本命令的独立用途。
func (p *entryVerifyPort) seal(ctx context.Context, tx *ent.Tx, in sealInput) (int64, error) {
	d := p.work.Doc
	use := data.SecretUse{Tenant: d.TenantID, Book: d.BookID, Case: d.CaseID, Command: p.command.ID, Company: d.CompanyKey, Subject: d.SubjectKey, Scope: in.scope}
	ref, err := p.store.Write(ctx, tx, data.SecretWrite{Use: use, Item: in.item, Plain: in.raw})
	return ref.ID, err
}

// correction 异议修改必须留下独立更正说明，普通修改不冒用代录原因。
func (p *entryVerifyPort) correction(ctx context.Context, tx *ent.Tx, record proxyRecord) (int64, error) {
	scope, change := record.scope, record.change
	disputed := scope.Review.Answer.State == "CHECK" || scope.Review.Answer.State == "ACCEPT"
	if change.Correction == "" {
		if disputed {
			return 0, roles.ErrInvalid
		}
		return 0, nil
	}
	return p.seal(ctx, tx, sealInput{item: "REASON", scope: "entry/correction", raw: []byte(change.Correction)})
}

// currentPlan 已有人员须重读当前资料，新人使用独立填写计划。
func (p *entryVerifyPort) currentPlan(ctx context.Context, tx *ent.Tx, form data.EntryForm) (perstore.EntryPlan, error) {
	root, err := data.EntryProfileRoot(ctx, tx, p.work.Doc)
	if err != nil || root == 0 {
		return form.IndependentPlan(), err
	}
	return p.plan(ctx, tx, form, root)
}

// proxyIdentityReceipts 证件每一面的资产版次独立于填写字段版次。
func proxyIdentityReceipts(c data.FormContent) string {
	var ids []string
	for _, file := range c.Originals.Files {
		if file.ID > 0 && file.Edition > 0 {
			ids = append(ids, fmt.Sprintf("%d:%d", file.ID, file.Edition))
		}
	}
	if len(ids) > 0 && c.Fields["identity.photo"].Ref > 0 {
		return strings.Join(ids, ",")
	}
	return ""
}

// checkPhotoReceipts 仅核对当前锁定的真实原件，旧版及跨单资产一律拒绝。
func (p *entryVerifyPort) checkPhotoReceipts(target data.FormTarget, values map[string]string) error {
	if target != formTarget(p.work.Doc) {
		return roles.ErrConflict
	}
	var content data.FormContent
	if json.Unmarshal(p.work.Doc.Form, &content) != nil || content.Revision != target.Revision {
		return roles.ErrConflict
	}
	// 只接受当前归单槽位，不能用同一企业不同单据的有效原件。
	current := photoValues(data.EntryForm{Content: content})
	for _, key := range []string{"identity.photo", "bank.photo"} {
		if current[key] != values[key] {
			return roles.ErrConflict
		}
	}
	return nil
}
