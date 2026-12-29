// 代录与本人保存共用核验依赖。逐项保留历史，不覆盖原核验人。
package data

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	r "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// edit 代录在待核验或退回允许改错，已批不得修改。
func (q EntryReviewCommand) edit(ctx context.Context, tx *ent.Tx, f *materialForm) error {
	if err := q.proxyWriter(ctx, tx, f); err != nil {
		return err
	}
	if err := q.associate(ctx, tx, f); err != nil {
		return err
	}
	return q.submitChanges(ctx, tx, &f.EntryForm)
}

// proxyWriter 区分原代录人与当前实际写入人，当前命令不能借用他人账号或其他企业的权限。
func (q EntryReviewCommand) proxyWriter(ctx context.Context, tx *ent.Tx, f *materialForm) error {
	if f.Mode != "PROXY" || f.Content.Reason <= 0 || f.Content.ProxyBy <= 0 || q.Reason != 0 || len(q.Items) != 0 {
		return roles.ErrForbidden
	}
	if f.Stage != "FILL" && f.Stage != "SUPPLEMENT" && f.Stage != "VERIFY" && f.Stage != "RETURNED" {
		return roles.ErrConflict
	}
	// 当前办理人不是原代录人时还须查实接手依据。
	if err := q.transferred(ctx, tx, f.Content.ProxyBy); err != nil {
		return err
	}
	return q.author(ctx, tx, f.row)
}

// author 实际经办必须与当前生效绑定、账号、命令和核准主体一致。
func (q EntryReviewCommand) author(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) error {
	a := EntryRegistration{Tenant: uint32(q.Tenant), Issuer: uint32(q.Member), Subject: d.SubjectKey, At: q.At}
	h, err := (EntryIssue{Registration: a, Binding: q.Binding}).handler(ctx, tx)
	if err != nil || h.PersonKey != q.Actor || int64(h.MemberID) != q.Member {
		return roles.ErrForbidden
	}
	cmd, err := tx.HcmCommand.Get(ctx, q.Command)
	if err != nil || cmd.TenantID != q.Tenant || !viewID(cmd.BookID, q.Book) {
		return roles.ErrForbidden
	}
	binding, err := tx.HcmPersonBinding.Get(ctx, q.Binding)
	if err != nil {
		return roles.ErrForbidden
	}
	// 既有审批命令使用账号、成员和绑定组成的审计键，资料证据使用自然人键。
	audited := fmt.Sprintf("u:%d:m:%d:b:%d", binding.UserID, q.Member, q.Binding)
	if cmd.ActorKey != q.Actor && cmd.ActorKey != audited {
		return roles.ErrForbidden
	}
	return nil
}

// submitChanges 只把本次已核实的材料写入对应字段，统一失效关联审核和保留经办记录。
func (q EntryReviewCommand) submitChanges(ctx context.Context, tx *ent.Tx, f *EntryForm) error {
	if len(q.Values) > 0 {
		f.Content.Revision = q.Target.Revision
	}
	if q.Action == "PROXY_SAVE" && len(q.Values) == 0 {
		return roles.ErrInvalid
	}
	if err := q.merge(f); err != nil {
		return err
	}
	// 经办身份由已核准的原单与接手记录决定，不能覆盖原代录事由和经办人。
	if err := q.finishProxy(ctx, tx, f); err != nil {
		return err
	}
	return q.rememberProxy(ctx, tx, f)
}

// finishProxy 代录提交不生成本人真实性勾选，须核实全部退回项。
func (q EntryReviewCommand) finishProxy(ctx context.Context, tx *ent.Tx, f *EntryForm) error {
	f.Content.Truth = 0
	if q.Action == "PROXY_SUBMIT" {
		if !f.CompleteReturns(q.Checked) {
			return roles.ErrConflict
		}
		f.Stage, f.Allowed, f.Content.Returns = "VERIFY", nil, nil
	}
	k := entryReviewScope{tenant: q.Tenant, book: q.Book, revision: q.Target.Revision}
	return k.invalidateItems(ctx, tx, q.Values, &f.Content)
}

// merge 只修改有权处理的字段，保留原受控值的历史依据。
func (q EntryReviewCommand) merge(f *EntryForm) error {
	for key, ref := range q.Values {
		old := f.Content.Fields[key]
		if !entryField(key) || !slices.Contains(q.Permitted, key) || ref <= 0 || ref == old.Ref {
			return roles.ErrInvalid
		}
		if (f.Stage == "FILL" || f.Stage == "SUPPLEMENT") && !f.CanEdit(key) {
			return roles.ErrForbidden
		}
		// 配对重封时，未改项仍按上一次真正修改的版次判断异议是否解决。
		value := FormValue{Ref: ref, Source: "PROXY", Edition: old.Edition + 1}
		if slices.Contains(q.Unchanged, key) {
			value.Unchanged = old.ChangedEdition()
		}
		f.Content.Fields[key] = value
	}
	return nil
}

// entryMatchChanged 查重组随身份依据变动升代。
func entryMatchChanged(values map[string]int64) bool {
	_, changed, _ := per.EntryRecheck(slices.Collect(maps.Keys(values)))
	return changed
}

// entryReviewScope 本次命令已核准的原单范围。
type entryReviewScope struct {
	tenant   int64 // 原企业
	book     int64 // 原账套
	revision int64 // 当前修订
}

// invalidateItems 只撤销本企业、原账套下同一修订的关联核验。
func (k entryReviewScope) invalidateItems(ctx context.Context, tx *ent.Tx, values map[string]int64, form *FormContent) error {
	if len(values) == 0 {
		return nil
	}
	keys, _, err := per.EntryRecheck(slices.Collect(maps.Keys(values)))
	if err != nil {
		return err
	}
	// 只为有历史结论的项目提升核验代，不改变原件版和补交版。
	rows, err := tx.HcmPerReview.Query().Where(r.TenantID(k.tenant), r.BookID(k.book), r.RevisionID(k.revision), r.Kind("FIELD"), r.ObjectKeyIn(keys...)).
		Select(r.FieldObjectKey, r.FieldGeneration).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		form.nextReview(row.ObjectKey, row.Generation)
	}
	// 旧操作人、决定及实际核看证据仍在原行。
	return tx.HcmPerReview.Update().Where(r.TenantID(k.tenant), r.BookID(k.book), r.RevisionID(k.revision), r.Kind("FIELD"), r.ObjectKeyIn(keys...), r.StateNEQ("INVALID")).
		SetState("INVALID").AddVersion(1).Exec(ctx)
}

// nextReview 受联动影响的七项比对与识别任务共用代次，整件独立重核。
func (c *FormContent) nextReview(key string, previous int32) {
	if field := reviewPhotoField(key); field != "" {
		if item, ok := c.Comparisons[field]; ok && item.Generation <= previous {
			item.Generation = previous + 1
			c.Comparisons[field] = item
		}
		return
	}
	if c.ReviewFloor == nil {
		c.ReviewFloor = map[string]int32{}
	}
	c.ReviewFloor[key] = max(c.ReviewFloor[key], previous+1)
}

// ReviewGeneration 非比对项目随字段版本更新，整卡联动还需超过旧核验代。
func (c FormContent) ReviewGeneration(key string) int32 {
	edition := c.Fields[key].Edition
	if edition <= 0 || edition >= 1<<31-1 {
		edition = 1
	}
	return max(int32(edition), c.ReviewFloor[key])
}

// check 一次核验批量写入，不能在同一次提交中更改值或覆盖之前的结论。
func (q EntryReviewCommand) check(ctx context.Context, tx *ent.Tx, material *materialForm) error {
	f := &material.EntryForm
	if f.Stage != "VERIFY" && f.Stage != "RETURNED" || len(q.Values) != 0 || q.Reason != 0 || len(q.Items) == 0 {
		return roles.ErrInvalid
	}
	if err := q.checkVersions(ctx, tx, material); err != nil {
		return err
	}
	rows := make([]*ent.HcmPerReviewCreate, 0, len(q.Items))
	// 整批校验通过后再写，退回项不能缺少说明。
	for _, item := range q.Items {
		if item.Generation <= 0 || item.Reason < 0 || !item.Pass && item.Reason == 0 {
			return roles.ErrInvalid
		}
		if !item.Pass && f.Mode == "SELF" && !q.reopen(f, item) {
			return roles.ErrInvalid
		}
		rows = append(rows, q.row(tx, item))
	}
	f.resumeReturnedReview()
	return tx.HcmPerReview.CreateBulk(rows...).Exec(ctx)
}

// resumeReturnedReview 重核通过与点名补交走不同的后续步骤。
func (f *EntryForm) resumeReturnedReview() {
	// 审批退回的本人稿首次复核通过即回到待核验，已点名补交的仍留在补交。
	if f.Stage == "RETURNED" && f.Mode == "SELF" && f.Content.Offer > 0 {
		f.Stage = "VERIFY"
	}
}

// checkVersions 通过和退回均不能被追加核验覆盖，旧代审查件不可复活。
func (q EntryReviewCommand) checkVersions(ctx context.Context, tx *ent.Tx, form *materialForm) error {
	// 先锁本单现行结论并确认本次项目未重复办理。
	if err := q.checkCurrent(ctx, tx, form.EntryForm); err != nil {
		return err
	}
	// 证据、查看记录和电话说明分别按各自来源回查。
	if err := q.checkProofs(ctx, tx, form); err != nil {
		return err
	}
	return q.verifyPhoneProofs(ctx, tx)
}

// checkCurrent 锁住现行结论，逐项必须有凭据且不能被同代覆盖。
func (q EntryReviewCommand) checkCurrent(ctx context.Context, tx *ent.Tx, form EntryForm) error {
	current, err := tx.HcmPerReview.Query().Where(r.TenantID(q.Tenant), r.BookID(q.Book), r.RevisionID(q.Target.Revision), r.Kind("FIELD")).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	// 经办改变时解除旧结论占用，保留原始核验行。
	current, err = q.activeReviews(ctx, tx, current, form)
	if err != nil {
		return err
	}
	// 同一经办代次内仍禁止覆盖。
	if err = q.currentItems(current); err != nil {
		return err
	}
	// 每项证据引用都必须明确来源。
	for _, item := range q.Items {
		if item.Proof <= 0 {
			return roles.ErrInvalid
		}
	}
	return nil
}

// checkProofs 先核旧证据凭据，再核本次查看记录。
func (q EntryReviewCommand) checkProofs(ctx context.Context, tx *ent.Tx, form *materialForm) error {
	// 旧证据按同修订和实际核验人整批回查。
	if ids := evidenceProofs(q.Items); len(ids) > 0 {
		k := reviewProofScope{tenant: q.Tenant, book: q.Book, revision: q.Target.Revision, member: q.Member, binding: q.Binding, actor: q.Actor, principal: q.Principal}
		if err := k.verify(ctx, tx, ids...); err != nil {
			return err
		}
	}
	// 逐项查看凭据按本次原件的版本回查。
	return q.verifyViewProofs(ctx, tx, form)
}

// evidenceProofs 只收旧证据类凭据，VIEW/PHONE 由各自作用域核对。
func evidenceProofs(items []EntryItemDecision) []int64 {
	var ids []int64
	for _, item := range items {
		if item.ProofKind == "" || item.ProofKind == "EVIDENCE" {
			ids = append(ids, item.Proof)
		}
	}
	return ids
}

// verifyViewProofs 核验查看凭据只认本次当事人、修订、原件版本和已展示记录。
func (q EntryReviewCommand) verifyViewProofs(ctx context.Context, tx *ent.Tx, form *materialForm) error {
	var items []EntryItemDecision
	for _, item := range q.Items {
		if item.ProofKind == "VIEW" {
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		return nil
	}
	s := entryReviewViewScope{tenant: q.Tenant, book: q.Book, caseID: q.Target.Case, revision: q.Target.Revision,
		ownerEpoch: q.OwnerEpoch, member: q.Member, binding: q.Binding, actor: q.Actor, command: q.Command}
	return s.verify(ctx, tx, items, form)
}

// verifyPhoneProofs 手机号和无原件材料只认本命令密封的核实说明。
func (q EntryReviewCommand) verifyPhoneProofs(ctx context.Context, tx *ent.Tx) error {
	var ids []int64
	for _, item := range q.Items {
		if item.ProofKind == "PHONE" || item.ProofKind == "NOTE" {
			ids = append(ids, item.Proof)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	s := entryReviewPhoneScope{tenant: q.Tenant, caseID: q.Target.Case, command: q.Command}
	return s.verify(ctx, tx, ids)
}

// currentItems 有效旧记录不可覆盖，已作废的核验须改代。
func (q EntryReviewCommand) currentItems(current []*ent.HcmPerReview) error {
	latest := map[string]int32{}
	for _, row := range current {
		latest[row.ObjectKey] = max(latest[row.ObjectKey], row.Generation)
		if row.State != "INVALID" {
			latest[row.ObjectKey] = 1<<31 - 1
		}
	}
	// 一次只能核同一项一次。
	for _, item := range q.Items {
		if !slices.Contains(per.EntryReviewItems(true, true), item.Key) || latest[item.Key] >= item.Generation {
			return roles.ErrConflict
		}
		latest[item.Key] = 1<<31 - 1
	}
	return nil
}

// CanReturnItem 本人仅能重交可编辑的原字段，共用资料和只读项均不开放。
func (f EntryForm) CanReturnItem(item string) bool {
	key := per.EntryCorrectionField(item)
	if f.shared && sharedField(key) {
		return false
	}
	return f.Mode == "SELF" && entryField(key) && !f.Content.Returns[key].ReadOnly
}

// reopen 持卡人及有效期只能重新交照片或原件，不能把派生字段交给本人修改。
func (q EntryReviewCommand) reopen(f *EntryForm, item EntryItemDecision) bool {
	key := per.EntryCorrectionField(item.Key)
	if !f.CanReturnItem(item.Key) || !slices.Contains(q.Permitted, key) {
		return false
	}
	// 补件原因和退回时版次成对保存。
	if f.Content.Returns == nil {
		f.Content.Returns = map[string]FormReturn{}
	}
	if prior, exists := f.Content.Returns[key]; exists {
		// 相同核验项已经由 currentItems 排除，照片和派生项可共用一次重拍。
		return f.moreReasons(key, prior, item.Reason)
	}
	f.Content.Returns[key] = FormReturn{Reason: item.Reason, Edition: f.Content.Fields[key].Edition}
	f.Stage = "SUPPLEMENT"
	f.Allowed = append(f.Allowed, key)
	return true
}

// row 核验人和实际命令由上层身份锁确定，原件说明一律只存引用。
func (q EntryReviewCommand) row(tx *ent.Tx, item EntryItemDecision) *ent.HcmPerReviewCreate {
	b := q.rowBase(tx, item)
	if item.PhotoState != "" {
		b.SetPhotoState(item.PhotoState)
	}
	// 只保存人工判断，不推算证件到期日期。
	if item.Key == "identity.expiry" && item.Expired != nil {
		status := "CURRENT"
		if *item.Expired {
			status = "EXPIRED"
		}
		b.SetPhotoState(status)
	}
	q.rowEvidence(b, item)
	return q.rowVerdict(b, item)
}

// rowBase 写入本项身份、代次和本项依据摘要。
func (q EntryReviewCommand) rowBase(tx *ent.Tx, item EntryItemDecision) *ent.HcmPerReviewCreate {
	basis := q.Digest
	if item.Basis != "" {
		basis = item.Basis
	}
	return tx.HcmPerReview.Create().SetTenantID(q.Tenant).SetBookID(q.Book).SetRevisionID(q.Target.Revision).
		SetKind("FIELD").SetSetDigest(ownerStamp(q.Member, q.Binding, q.OwnerEpoch)).SetObjectKey(item.Key).SetGeneration(item.Generation).SetBasisDigest(basis).
		SetActorKey(q.Actor).SetMemberID(q.Member).SetBindingID(q.Binding).SetCommandID(q.Command).SetDecidedAt(q.At)
}

// rowEvidence 证据列只指向人证证据，查看记录与密封说明不混用外键。
func (q EntryReviewCommand) rowEvidence(b *ent.HcmPerReviewCreate, item EntryItemDecision) {
	if item.ProofKind == "" || item.ProofKind == "EVIDENCE" {
		b.SetProofID(item.Proof)
	}
	if item.SourceKey != "" {
		b.SetSourceKey(item.SourceKey)
	}
	if item.Reason > 0 {
		b.SetReasonRef(item.Reason)
	}
	if q.Principal != "" {
		b.SetPrincipalKey(q.Principal)
	}
}

// rowVerdict 通过和退回分别写入固定结论和状态。
func (q EntryReviewCommand) rowVerdict(b *ent.HcmPerReviewCreate, item EntryItemDecision) *ent.HcmPerReviewCreate {
	if item.Pass {
		return b.SetVerdict("CONFIRMED").SetState("PASSED")
	}
	return b.SetVerdict("RETURNED").SetState("RETURNED")
}

// moreReasons 仅给本批已开放的可改项追加原因，不重复开放字段或覆盖原版。
func (f *EntryForm) moreReasons(key string, prior FormReturn, reason int64) bool {
	if prior.ReadOnly || prior.Reason <= 0 || !slices.Contains(f.Allowed, key) {
		return false
	}
	if prior.Reason != reason && !slices.Contains(prior.More, reason) {
		prior.More = append(prior.More, reason)
		f.Content.Returns[key] = prior
	}
	return true
}
