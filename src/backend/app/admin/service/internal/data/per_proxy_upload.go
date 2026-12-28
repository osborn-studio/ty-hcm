// 代录与本人共用密封、传送、原件槽位和比对算法，经办身份和本人入口分别核实。
package data

import (
	"context"
	"fmt"
	"slices"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ProxyMaterials 经办命令由办理权限和原单范围核准，不能借用本人的受限会话。
type ProxyMaterials struct {
	Disputed   []string           // 本次已核实的原异议项
	Correction int64              // 本次异议更正的密封说明引用
	Store      SecretRepo         // 当前经办的签入身份和资料服务
	Review     EntryReviewCommand // 已核经办、业务原单和准许填写范围
}

// load 只允许真实签入经办本人，不能从页面指定原身份或已写好的材料编号。
func (m ProxyMaterials) load(ctx context.Context, tx *ent.Tx) (reviewDocket, *materialForm, error) {
	a, q := m.Store.Session, m.Review
	if m.Store.Keys == nil || int64(a.TenantID) != q.Tenant || a.BookID != q.Book || int64(a.MembershipID) != q.Member || len(q.Values) > 0 {
		return reviewDocket{}, nil, roles.ErrForbidden
	}
	if q.Action != "PROXY_SAVE" && q.Action != "PROXY_SUBMIT" || q.Action != "PROXY_SUBMIT" && len(q.Checked) > 0 {
		return reviewDocket{}, nil, roles.ErrInvalid
	}
	q.At = time.Now().UTC()
	k, err := q.current(ctx, tx)
	if err != nil {
		return k, nil, err
	}
	// 触发只读现值重认时旧命令不得继续覆盖当前事实。
	f, err := q.draft(ctx, tx, k)
	if err != nil {
		return k, nil, err
	}
	return k, f, q.proxyWriter(ctx, tx, f)
}

// Save 仅受理本次实际录入值，切换证件类型须和号码成对写入。
func (m ProxyMaterials) Save(ctx context.Context, tx *ent.Tx, values map[string]string) error {
	q, a := m.Review, m.Store.Session
	if tx == nil {
		return roles.ErrInvalid
	}
	key := materialTarget{tenant: q.Tenant, book: q.Book, user: int64(a.UserID), binding: q.Binding, root: q.Target.Case}
	if err := m.Store.lockRequest(ctx, tx, key); err != nil {
		return err
	}
	k, f, err := m.load(ctx, tx)
	if err != nil {
		return err
	}
	// 只用当前经办自己的命令完成密封，不能伪造之前的姓名或证件类型。
	q.Values = make(map[string]int64)
	if err = m.seal(ctx, tx, f, proxyEdit{values, q.Values}); err != nil {
		return err
	}
	if err = q.saveMaterials(ctx, tx, k, f); err != nil {
		return err
	}
	return m.afterSave(ctx, tx, k)
}

// afterSave 签署后按完成动作留证，普通保存仅签名。
func (m ProxyMaterials) afterSave(ctx context.Context, tx *ent.Tx, k reviewDocket) error {
	if err := m.signProxy(ctx, tx, k); err != nil {
		return err
	}
	return m.settleOnSubmit(ctx, tx, k)
}

// settleOnSubmit 代录提交时按经办身份查重，普通保存不重复留证。
func (m ProxyMaterials) settleOnSubmit(ctx context.Context, tx *ent.Tx, k reviewDocket) error {
	if m.Review.Action != "PROXY_SUBMIT" {
		return nil
	}
	d, err := tx.HcmPerDocket.Get(ctx, k.row.ID)
	if err != nil {
		return err
	}
	a := flow.Actor{MemberID: uint32(m.Review.Member), BindingID: m.Review.Binding, PersonKey: m.Review.Actor}
	return m.Store.SettleNames(ctx, tx, nameSubmit{Docket: d, Actor: a, Command: m.Review.Command, At: m.Review.At})
}

// saveMaterials 复用核验失效和经办留证，表单与密文同事务生效。
func (q EntryReviewCommand) saveMaterials(ctx context.Context, tx *ent.Tx, k reviewDocket, f *materialForm) error {
	q.At = time.Now().UTC()
	if err := q.submitChanges(ctx, tx, &f.EntryForm); err != nil {
		return err
	}
	return q.persist(ctx, tx, k, f.EntryForm)
}

// proxyEdit 限定本次输入与密封完成后的一次性输出。
type proxyEdit struct {
	input map[string]string // 服务端已核准的字段值
	refs  map[string]int64  // 本次写入的密文引用
}

// seal 核验中允许原经办改错但不转换实际办理阶段，补交时只可改退回项。
func (m ProxyMaterials) seal(ctx context.Context, tx *ent.Tx, f *materialForm, v proxyEdit) error {
	q := m.Review
	for key := range v.input {
		if !slices.Contains(q.Permitted, key) || f.shared && sharedField(key) {
			return roles.ErrForbidden
		}
	}
	draft := *f
	if draft.Stage == "VERIFY" || draft.Stage == "RETURNED" {
		draft.Stage, draft.Allowed = "FILL", q.Permitted
	}
	// 证件、整卡、未退回的配对项与本人录入完全一致。
	w := EntryMaterials{Store: m.Store, Command: q.Command, Write: SelfWrite{Values: v.refs}}
	if err := w.sealValues(ctx, tx, &draft, v.input); err != nil {
		return err
	}
	f.Content = draft.Content
	return nil
}

// Upload 正式传送每一步仍要核准当前原单和本次负责的槽位。
func (m ProxyMaterials) Upload() UploadRepo { return UploadRepo{Store: m.Store, Guard: m.guard} }

// uploadTarget 代录仅可写当前命令指向的办理单修订。
func (q EntryReviewCommand) uploadTarget(p UploadPlan) bool {
	return q.Action == "PROXY_SAVE" && p.Tenant == q.Tenant && p.Book == q.Book && p.Case == q.Target.Case && p.Person == 0 && p.Command == q.Command && p.Target == fmt.Sprintf("entry/%d/%d", q.Target.Case, q.Target.Revision)
}

// guard 更换实际经办、材料版号及原件归属均须重新申请。
func (m ProxyMaterials) guard(ctx context.Context, tx *ent.Tx, p UploadPlan) error {
	q := m.Review
	if !q.uploadTarget(p) {
		return roles.ErrConflict
	}
	if p.Actor != q.Actor || p.Principal != q.Principal || p.Binding != q.Binding || p.Member != q.Member || !slices.Contains(q.Permitted, photoKey(p)) {
		return roles.ErrForbidden
	}
	_, f, err := m.load(ctx, tx)
	if err != nil {
		return err
	}
	// 只接受当前可编辑项的下一版，不借旧命令覆盖新照片。
	if !f.Content.nextAsset(p) {
		return roles.ErrConflict
	}
	if (f.Stage == "FILL" || f.Stage == "SUPPLEMENT") && !f.CanEdit(photoKey(p)) {
		return roles.ErrForbidden
	}
	return nil
}

// Attach 归单时再次核准命令、类型及填写人，材料和原稿要么一起生效要么一起回滚。
func (m ProxyMaterials) Attach(ctx context.Context, p UploadPlan, declaration string) (UploadedAsset, error) {
	q := m.Review
	if m.Store.DB == nil || declaration != p.Category {
		return UploadedAsset{}, roles.ErrInvalid
	}
	row, err := m.Store.DB.HcmPerDocket.Query().Where(d.TenantID(q.Tenant), d.BookID(q.Book), d.CaseID(q.Target.Case), d.Kind("ENTRY")).Only(ctx)
	if err != nil || !q.matches(row) {
		return UploadedAsset{}, roles.ErrConflict
	}
	use := entryUse(row, q.Command, fmt.Sprintf("%s/%s/%d", photoKey(p), p.Category, p.Sequence))
	// 编号只能来自已校验合件，锁内重新核对用途、版本和原件槽位。
	a := Adoption{Use: use}
	a.Bind = func(ctx context.Context, tx *ent.Tx, x UploadedAsset) error {
		return q.attachPhoto(ctx, tx, photoKey(p), x)
	}
	return m.Upload().Attach(ctx, p, a)
}

// attachPhoto 归单和回执共用上传事务，任一步失败都不能留下半份结果。
func (q EntryReviewCommand) attachPhoto(ctx context.Context, tx *ent.Tx, field string, x UploadedAsset) error {
	q.Values = map[string]int64{field: x.ID}
	q.At = time.Now().UTC()
	if err := RecordEntryReview(ctx, tx, q); err != nil {
		return err
	}
	return tx.HcmCommand.UpdateOneID(q.Command).SetResultRef(fmt.Sprintf("asset:%d:%d", x.ID, x.Edition)).Exec(ctx)
}
