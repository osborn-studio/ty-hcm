// 只从当前办理记录解析受控引用。任务本身不携带比对原文或用户指定的存储路径。
package data

import (
	"context"
	"encoding/json"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
)

// Comparison 记录本字段核验代次及对照值的不可变引用，姓名由持卡人和证件姓名共用。
type Comparison struct {
	Asset      int64      // 业务方指定的当前照片。
	Generation int32      // 本字段的核验代次。
	Value      SecretLink // 录入值密文，不含可变行版。
	Scope      string     // 该录入值的受控用途。
}

// comparisonForm 只取受控引用，原有登记、版本等字段仍由上游管理。
type comparisonForm struct {
	Revision  int64                         `json:"revision"`    // 当前修订。
	Originals per.OriginalSet               `json:"originals"`   // 证件原件。
	Card      per.Original                  `json:"card"`        // 本人的银行卡照片，不得混入审批必看件。
	Fields    map[per.PhotoField]Comparison `json:"comparisons"` // 逐项定位。
}

// CurrentPhoto 上游建立本机任务和锁内复验使用同一套依据。
func CurrentPhoto(d *ent.HcmPerDocket, field per.PhotoField, day, engine string) (per.PhotoRequest, error) {
	var f comparisonForm
	if d == nil || json.Unmarshal(d.Form, &f) != nil || f.Revision != d.RevisionID {
		return per.PhotoRequest{}, errSecret
	}
	return f.request(d, field, day, engine)
}

// CurrentReadingPhoto 按机器任务的实际依据查找已完成读数。查询跨引擎，不能用人工核验的逐项依据。
func CurrentReadingPhoto(d *ent.HcmPerDocket, field per.PhotoField, day string) (per.PhotoRequest, error) {
	return CurrentPhoto(d, field, day, "READING")
}

// request 本次代次、经办责任和录入值决定结果是否仍有效，密钥轮换不改变身份。
func (f comparisonForm) request(d *ent.HcmPerDocket, field per.PhotoField, day, engine string) (per.PhotoRequest, error) {
	c, file, ok := f.source(field)
	if !ok || !c.registered(d.TenantID) || (d.Kind != "ENTRY" && d.Kind != "CARD") || d.OwnerEpoch <= 0 || d.FillEpoch <= 0 {
		return per.PhotoRequest{}, errSecret
	}
	if field != per.IDExpiry {
		day = ""
	} else if _, err := time.Parse(time.DateOnly, day); err != nil {
		return per.PhotoRequest{}, errSecret
	}
	// 人工核验按本项代次、录入引用、原件、经办和本项日期判断，机器读数另绑定业务主体。
	b, err := photoDigestInput(d, c, file, photoContext{engine, field, f.Originals.Document, day})
	if err != nil {
		return per.PhotoRequest{}, errSecret
	}
	// 只返回非敏感版本依据。
	j := per.PhotoRequest{Tenant: d.TenantID, Book: d.BookID, Revision: d.RevisionID, Generation: c.Generation, Engine: engine,
		PhotoVersion: per.PhotoVersion{Field: field, Asset: file.ID, Edition: file.Edition, Basis: sumText(b)}}
	if !j.Valid() {
		return per.PhotoRequest{}, errSecret
	}
	return j, nil
}

// photoContext 当前项目的识别方式、证件类型和有效期核对日。
type photoContext struct {
	engine   string         // 本机识别或人工比对
	field    per.PhotoField // 核验项
	document string         // 身份证件种类
	day      string         // 仅有效期核验传入
}

// photoDigestInput 手机、材料或补交阶段变化不能影响未变的证件和银行卡。
func photoDigestInput(d *ent.HcmPerDocket, c Comparison, file per.Original, p photoContext) ([]byte, error) {
	// 换卡独立单沿用原有整单依据。入职卡照不依赖身份证类型。
	if file.Category == "BANK_CARD" && (d.Kind == "ENTRY" || p.engine == "MANUAL") {
		p.document = ""
	}
	if p.engine == "MANUAL" {
		return json.Marshal([]any{d.CaseID, d.RevisionID, d.OwnerEpoch, p.field, c, file, p.document, p.day})
	}
	// 本人声明会切填写代次和整单摘要，核验仅沿用同一主体、经办和同一项的读数。
	if d.Kind == "ENTRY" {
		return json.Marshal([]any{d.CaseID, d.RevisionID, d.SubjectKey, d.OwnerEpoch, d.OwnerBindingID, p.field, c, file, p.document, p.day})
	}
	return json.Marshal([]any{d.CaseID, d.RevisionID, d.OwnerEpoch, d.FillEpoch, d.BasisDigest, p.field, c, file, p.document, p.day})
}

// source 持卡人只能取员工姓名，不能从请求或其他人员提供姓名。
func (f comparisonForm) source(field per.PhotoField) (Comparison, per.Original, bool) {
	c := f.Fields[field]
	if field == per.CardHolder {
		name := f.Fields[per.IDName]
		c.Value, c.Scope = name.Value, name.Scope
	}
	if !c.matches(field) {
		return c, per.Original{}, false
	}
	if field == per.CardBank || field == per.CardNumber || field == per.CardHolder {
		return c, f.Card, f.Card.ID == c.Asset && f.Card.Category == "BANK_CARD"
	}
	// 识别可早于齐件送审，只取本项登记的一面。
	if f.Originals.Document == "" || f.Originals.Other == (f.Originals.Document == "ID") {
		return c, per.Original{}, false
	}
	for _, file := range f.Originals.Files {
		if file.ID == c.Asset && file.Category != "BANK_CARD" {
			return c, file, true
		}
	}
	return c, per.Original{}, false
}

// registered 密文定位必须完整，禁止让错误任务进入识别领取流程。
func (c Comparison) registered(tenant int64) bool {
	if c.Value.Item == "" {
		return c.Value == (SecretLink{})
	}
	return c.Value.ID > 0 && c.Value.Tenant == tenant && c.Value.UID != "" && c.Scope != ""
}

// matches 没有对应的已核原值不能借另一字段的密文核验。
func (c Comparison) matches(field per.PhotoField) bool {
	if c.Asset <= 0 || c.Generation <= 0 {
		return false
	}
	switch field {
	case per.IDExpiry, per.IDType:
		return c.Value == (SecretLink{}) && c.Scope == ""
	case per.IDNumber:
		return c.Value.Item == "ID" && c.Scope != ""
	case per.IDName, per.CardHolder:
		return c.Value.Item == "NAME" && c.Scope != ""
	case per.CardBank, per.CardNumber:
		return c.Value.Item == "CARD" && c.Scope != ""
	}
	return false
}

// ComparisonTarget 已锁定原单和经办人后确定本字段的照片、原值及使用依据。
func ComparisonTarget(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, j per.PhotoRequest) (RecognitionTarget, error) {
	var f comparisonForm
	if json.Unmarshal(d.Form, &f) != nil || f.Revision != d.RevisionID {
		return RecognitionTarget{}, errSecret
	}
	c, file, ok := f.source(j.Field)
	if !ok || file.ID != j.Asset || file.Edition != j.Edition || c.Generation != j.Generation {
		return RecognitionTarget{}, errSecret
	}
	// 其他证件强制人工核验，银行卡独立于证件类型。
	target := RecognitionTarget{Job: j, Input: c, Target: per.PhotoTarget{Field: j.Field}}
	if file.Category != "BANK_CARD" {
		target.Target.OtherDocument = f.Originals.Other
	}
	if j.Field == per.IDType {
		target.Target.Value = f.Originals.Document
	}
	// 只查元数据，不在业务授权回调内逆序锁定载体。
	if err := target.loadPhoto(ctx, tx, d, file); err != nil {
		return RecognitionTarget{}, errSecret
	}
	return target, nil
}

// loadPhoto 真实密文和使用范围必须同时指向本企业、本单和同一登记人。
func (t *RecognitionTarget) loadPhoto(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, file per.Original) error {
	row, err := tx.HcmPerSecret.Query().Where(s.TenantID(d.TenantID), s.CaseID(d.CaseID), s.ID(file.Secret), s.UID(file.UID), s.Item("ASSET"),
		s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).
		Select(s.FieldID, s.FieldUID, s.FieldTenantID, s.FieldItem, s.FieldVersion, s.FieldCommandID).Only(ctx)
	if err != nil || row.CommandID == nil {
		return errSecret
	}
	t.Asset = UploadedAsset{ID: file.ID, Edition: file.Edition, Category: file.Category, Ref: reference(row)}
	// 期限由调用侧在资料锁内复核。
	use, err := tx.HcmPerRetention.Query().Where(u.TenantID(d.TenantID), u.SecretID(row.ID), u.BookID(d.BookID), u.CaseID(d.CaseID),
		u.CompanyKey(d.CompanyKey), u.SubjectKey(d.SubjectKey), u.ScopeKey(file.Scope), u.State("OPEN"), u.ClosedAtIsNil()).Only(ctx)
	if err != nil {
		return errSecret
	}
	t.Use = SecretUse{Tenant: d.TenantID, Book: d.BookID, Case: d.CaseID, Command: *row.CommandID, Company: d.CompanyKey, Subject: d.SubjectKey, Scope: file.Scope, Due: use.DueAt}
	return nil
}
