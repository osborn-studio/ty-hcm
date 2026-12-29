// 原单的填写资格从实际账号和登记反查。工资、个人资料和操作原因仅留引用。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	docket "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	access "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryRefs 受控资料引用，只允许已在本单密封的记录。
type EntryRefs struct {
	Rehire  *RehireCopy `json:"-"`                        // 仅本次发单事务可用的复聘授权和资料仓储
	Offer   int64       `json:"offer,string"`             // 核准安排
	Reason  int64       `json:"reason,string,omitempty"`  // 代录原因及说明
	ProxyBy int64       `json:"proxyBy,string,omitempty"` // 实际代录人绑定
	ProxyAt *time.Time  `json:"proxyAt,omitempty"`        // 开始代录时间
}

// openDocket 发单时启用首个填写人，不建立正式档案、工号、审批待办或编制预留。
func (v EntryIssue) openDocket(ctx context.Context, tx *ent.Tx, refs EntryRefs, date time.Time) error {
	form, err := v.offerForm(refs)
	if err != nil {
		return err
	}
	// 写入实际填报范围，不能把任职安排加入本人可写集合。
	fields, err := entryWritable(v.Writable)
	if err != nil {
		return err
	}
	writer, err := v.writer(ctx, tx)
	if err != nil {
		return err
	}
	if err = v.enable(ctx, tx, fillStart{form: form, fields: fields, writer: writer, date: date}); err != nil {
		return err
	}
	return v.reserveEntry(ctx, tx)
}

// fillStart 本次核准填写的必要数据。
type fillStart struct {
	form   []byte    // 核准的受控引用
	fields []byte    // 最小可写集合
	writer string    // 绑定的填写人
	date   time.Time // 入职日期
}

// checkDraft 核对同一原单现有办理稿，已有办理稿时必须显式提交原版本。
func (v EntryIssue) checkDraft(ctx context.Context, tx *ent.Tx) error {
	a := v.Registration
	d, err := tx.HcmPerDocket.Query().Where(docket.TenantID(int64(a.Tenant)), docket.BookID(a.Book),
		docket.CaseID(a.Case), docket.RevisionID(v.Revision)).ForUpdate().Only(ctx)
	if ent.IsNotFound(err) && v.DocketVersion == 0 {
		return nil
	}
	if err != nil {
		return err
	}
	// 不能覆盖他人、异主体或已发起的单据。
	subject := a.Subject
	if v.DraftSubject != "" {
		subject = v.DraftSubject
	}
	if d.Kind != "ENTRY" || d.Stage != "DRAFT" || d.WriterRef != nil || d.Version != v.DocketVersion || d.OwnerBindingID != v.Binding ||
		d.OwnerMember != int64(a.Issuer) || d.SubjectKey != subject || d.CompanyKey != a.Company || d.OrgID != int64(v.Store) {
		return roles.ErrConflict
	}
	return nil
}

// enable 已持锁的办理稿切换填写代次，直接发起才新建记录。
func (v EntryIssue) enable(ctx context.Context, tx *ent.Tx, f fillStart) error {
	a := v.Registration
	if v.DocketVersion > 0 {
		n, err := tx.HcmPerDocket.Update().Where(docket.TenantID(int64(a.Tenant)), docket.BookID(a.Book), docket.CaseID(a.Case),
			docket.RevisionID(v.Revision), docket.Version(v.DocketVersion), docket.Stage("DRAFT")).AddVersion(1).AddFillEpoch(1).
			SetSubjectKey(a.Subject).SetEffectiveOn(f.date).SetStage("FILL").SetFillMode(v.Mode).SetWriterRef(f.writer).SetAllowedFields(f.fields).
			SetBasisDigest(a.BodyDigest).SetForm(f.form).SetUpdatedAt(a.At).Save(ctx)
		if err == nil && n != 1 {
			return roles.ErrConflict
		}
		return err
	}
	// 首次发起从第一代开始。
	return tx.HcmPerDocket.Create().SetTenantID(int64(a.Tenant)).SetBookID(a.Book).SetCaseID(a.Case).
		SetRootCaseID(a.Case).SetRevisionID(v.Revision).SetKind("ENTRY").SetSubjectKey(a.Subject).SetCompanyKey(a.Company).
		SetOrgID(int64(v.Store)).SetOwnerMember(int64(a.Issuer)).SetOwnerBindingID(v.Binding).SetEffectiveOn(f.date).
		SetStage("FILL").SetFillMode(v.Mode).SetWriterRef(f.writer).SetFillEpoch(1).SetAllowedFields(f.fields).
		SetBasisDigest(a.BodyDigest).SetForm(f.form).Exec(ctx)
}

// offerForm 经办和时间由平台身份与时钟填写，不能经密封回执夹带。
func (v EntryIssue) offerForm(refs EntryRefs) ([]byte, error) {
	if refs.Offer <= 0 || refs.ProxyBy != 0 || refs.ProxyAt != nil {
		return nil, roles.ErrInvalid
	}
	// 代录只能在留因后开放。
	if v.Mode == "PROXY" {
		if refs.Reason <= 0 {
			return nil, roles.ErrInvalid
		}
		refs.ProxyBy, refs.ProxyAt = v.Binding, &v.Registration.At
	} else if refs.Reason != 0 {
		return nil, roles.ErrInvalid
	}
	return json.Marshal(refs)
}

// writer 本人资格绑定核准登记和账号，代录只认当前经办人。
func (v EntryIssue) writer(ctx context.Context, tx *ent.Tx) (string, error) {
	if v.Mode == "PROXY" {
		return fmt.Sprintf("binding:%d", v.Binding), nil
	}
	// 以实际入职入口确定账号，不接受前端人员键。
	a := v.Registration
	e, err := tx.HcmPerEntryAccess.Query().Where(access.TenantID(int64(a.Tenant)), access.BookID(a.Book),
		access.CaseID(a.Case), access.StateNEQ("INVALID")).ForUpdate().Only(ctx)
	if err != nil {
		return "", err
	}
	return entryWriter(e), nil
}

// entryWriter 待激活和正式绑定后保持同一登记及同一账号，代次由入口另核。
func entryWriter(e *ent.HcmPerEntryAccess) string {
	return fmt.Sprintf("registration:%d:user:%d", e.RegistrationID, e.UserID)
}

// entryWritable 按本人及代录字段白名单检查，拒绝权限夹带和重复项。
func entryWritable(keys []string) ([]byte, error) {
	unique := map[string]bool{}
	// 按最小可编辑单元检查，持卡人固定为本人。
	for _, key := range keys {
		if !entryField(key) || unique[key] {
			return nil, roles.ErrInvalid
		}
		unique[key] = true
	}
	if len(keys) == 0 {
		return []byte("[]"), nil
	}
	return json.Marshal(keys)
}

// entryField 工资、工号和审批结论不在可写集合中。
func entryField(key string) bool {
	switch key {
	case "name", "phone", "identity.kind", "identity.number", "identity.photo", "bank.name", "bank.number", "bank.photo", "registration", "materials":
		return true
	default:
		return false
	}
}
