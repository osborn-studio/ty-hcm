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
	return k.invalidateItems(ctx, tx, q.Values)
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
		f.Content.Fields[key] = FormValue{Ref: ref, Source: "PROXY", Edition: old.Edition + 1}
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
func (k entryReviewScope) invalidateItems(ctx context.Context, tx *ent.Tx, values map[string]int64) error {
	if len(values) == 0 {
		return nil
	}
	keys, _, err := per.EntryRecheck(slices.Collect(maps.Keys(values)))
	if err != nil {
		return err
	}
	// 旧操作人、决定及实际核看证据仍在原行。
	return tx.HcmPerReview.Update().Where(r.TenantID(k.tenant), r.BookID(k.book), r.RevisionID(k.revision), r.Kind("FIELD"), r.ObjectKeyIn(keys...), r.StateNEQ("INVALID")).
		SetState("INVALID").AddVersion(1).Exec(ctx)
}

// check 一次核验批量写入，不能在同一次提交中更改值或覆盖之前的结论。
func (q EntryReviewCommand) check(ctx context.Context, tx *ent.Tx, f *EntryForm) error {
	if f.Stage != "VERIFY" && f.Stage != "RETURNED" || len(q.Values) != 0 || q.Reason != 0 || len(q.Items) == 0 {
		return roles.ErrInvalid
	}
	if err := q.checkVersions(ctx, tx); err != nil {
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
	return tx.HcmPerReview.CreateBulk(rows...).Exec(ctx)
}

// checkVersions 通过和退回均不能被追加核验覆盖，旧代审查件不可复活。
func (q EntryReviewCommand) checkVersions(ctx context.Context, tx *ent.Tx) error {
	current, err := tx.HcmPerReview.Query().Where(r.TenantID(q.Tenant), r.BookID(q.Book), r.RevisionID(q.Target.Revision), r.Kind("FIELD")).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	if err = q.currentItems(current); err != nil {
		return err
	}
	// 对应同一修订和核验人，一次核完本批实际证据。
	ids := make([]int64, 0, len(q.Items))
	for _, item := range q.Items {
		if item.Proof <= 0 {
			return roles.ErrInvalid
		}
		ids = append(ids, item.Proof)
	}
	k := reviewProofScope{tenant: q.Tenant, book: q.Book, revision: q.Target.Revision, member: q.Member, binding: q.Binding, actor: q.Actor, principal: q.Principal}
	return k.verify(ctx, tx, ids...)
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

// reopen 持卡人及有效期只能重新交照片或原件，不能把派生字段交给本人修改。
func (q EntryReviewCommand) reopen(f *EntryForm, item EntryItemDecision) bool {
	key := per.EntryCorrectionField(item.Key)
	if !entryField(key) || !slices.Contains(q.Permitted, key) {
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
	b := tx.HcmPerReview.Create().SetTenantID(q.Tenant).SetBookID(q.Book).SetRevisionID(q.Target.Revision).
		SetKind("FIELD").SetObjectKey(item.Key).SetGeneration(item.Generation).SetBasisDigest(q.Digest).SetProofID(item.Proof).
		SetActorKey(q.Actor).SetMemberID(q.Member).SetBindingID(q.Binding).SetCommandID(q.Command).SetDecidedAt(q.At)
	if item.Reason > 0 {
		b.SetReasonRef(item.Reason)
	}
	if q.Principal != "" {
		b.SetPrincipalKey(q.Principal)
	}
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
