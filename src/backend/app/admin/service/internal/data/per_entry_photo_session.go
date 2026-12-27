// 本人证件和卡照沿用临时密文分块、验真、归单及统一锁序，不接受请求方指定业务归属。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	c "go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryUpload 每次请求仅限本次获准的原单、账号、用途及照片版。
type EntryUpload struct {
	materials *EntryMaterials // 分项密封的本人稿，早期原单沿用暂存清单
	self      EntryReader     // 本人准入及原单页
	store     SecretRepo      // 已选企业的材料服务
	plan      UploadPlan      // 原始首传意图
	use       SecretUse       // 命令关联的正式用途
}

// Photos 文件声明提供格式和长度，归属来自已经核定的登记和当前指令。
func (q EntryReader) Photos(store SecretRepo, doc *ent.HcmPerDocket, p UploadPlan) (EntryUpload, error) {
	if !q.current() || doc == nil || !q.photoRight(doc, p.Category) || p.Command <= 0 || p.Sequence <= 0 || p.Edition <= 0 {
		return EntryUpload{}, roles.ErrForbidden
	}
	if err := store.EntryMaterials(doc.TenantID, "TEMP", "ASSET"); err != nil {
		return EntryUpload{}, err
	}
	u := EntryUpload{self: q, store: store, use: issuedUse(doc, p.Command, p.Category)}
	// 只允许本人的当前绑定上传，清除外部填写的人员与代理关系。
	u.store.Session = q.Actor
	p.Tenant, p.Book, p.Case, p.Person = doc.TenantID, doc.BookID, doc.CaseID, u.use.Person
	p.Member, p.Binding, p.Actor, p.Principal = q.Access.MemberID, *q.Access.BindingID, doc.SubjectKey, ""
	p.Target = fmt.Sprintf("ENTRY/%d/%d/%d/%d", doc.CaseID, doc.RevisionID, q.Page.OwnerEpoch, q.Page.FillEpoch)
	u.plan = p
	return u, nil
}

// photoRight 代录、旁观及只读入口均不得使用本人的上传会话。
func (q EntryReader) photoRight(doc *ent.HcmPerDocket, category string) bool {
	if doc.Kind != "ENTRY" || doc.FillMode != "SELF" || q.Access.State != "WRITABLE" || !q.forEntry(doc) || q.Grant.Root != doc.SubjectKey {
		return false
	}
	if doc.TenantID != q.Access.TenantID || doc.BookID != q.Access.BookID || doc.CaseID != q.Page.Case || doc.RevisionID != q.Page.Revision {
		return false
	}
	action := map[string]string{"FILL": "SAVE", "SUPPLEMENT": "SUPPLEMENT"}[doc.Stage]
	field := photoKey(UploadPlan{Category: category})
	var allowed []string
	return action != "" && slices.Contains(q.Grant.Allowed, action) && field != "" && json.Unmarshal(doc.AllowedFields, &allowed) == nil && slices.Contains(allowed, field)
}

// checked 在 0020 取得人员锁和原单锁后只重读页面和准入，不重取外层锁。
func (u EntryUpload) checked(ctx context.Context, tx *ent.Tx, p UploadPlan) error {
	if u.materials != nil {
		return u.materials.uploadGuard(ctx, tx, p)
	}
	q := u.self
	doc, err := q.Page.current(ctx, tx, q.Actor)
	if err != nil || !q.current() || !q.photoRight(doc, p.Category) || issuedUse(doc, p.Command, p.Category) != u.use {
		return roles.ErrForbidden
	}
	if err = q.authorize(ctx, tx); err != nil {
		return err
	}
	_, err = u.command(ctx, tx)
	return err
}

// command 上传指令不可借给其他门店、主体、修订或用途。
func (u EntryUpload) command(ctx context.Context, tx *ent.Tx) (*ent.HcmCommand, error) {
	p := u.plan
	return tx.HcmCommand.Query().Where(c.ID(p.Command), c.TenantID(p.Tenant), c.BookID(p.Book), c.ActorKey(p.Actor), c.ActionCode("PER_ASSET"),
		c.ObjectKey(fmt.Sprintf("case:%d", p.Case)), c.Outcome("COMPLETED"), c.ResultRef(fmt.Sprint(u.self.Page.Revision))).Only(ctx)
}

// uploader 每次调用保留一致的锁内守卫。
func (u EntryUpload) uploader() UploadRepo { return UploadRepo{Store: u.store, Guard: u.checked} }

// Begin 复用首次上传及改错期限。
func (u EntryUpload) Begin(ctx context.Context) (UploadTicket, error) {
	return u.uploader().Begin(ctx, u.plan)
}

// Receive 不允许单块更换原始上传声明。
func (u EntryUpload) Receive(ctx context.Context, part UploadPart) (int, error) {
	part.Plan = u.plan
	return u.uploader().Receive(ctx, part)
}

// Attach 文件归单、原件版、原单及审计同成同败。
func (u EntryUpload) Attach(ctx context.Context) (per.Original, error) {
	asset, err := u.adopt(ctx)
	if err != nil {
		return per.Original{}, err
	}
	return u.original(asset), nil
}

// adopt 首次归单、逐项补交和早期暂存稿共用 0020，只有原单的写回格式不同。
func (u EntryUpload) adopt(ctx context.Context) (UploadedAsset, error) {
	a := Adoption{Use: u.use, Bind: u.bind}
	if u.materials != nil {
		a.Bind = u.place
	}
	return u.uploader().Attach(ctx, u.plan, a)
}

// original 只保留审批和识别所需的不可变定位。
func (u EntryUpload) original(a UploadedAsset) per.Original {
	return per.Original{ID: a.ID, Edition: a.Edition, Secret: a.Ref.ID, UID: a.Ref.UID, Category: a.Category, Scope: u.use.Scope}
}
