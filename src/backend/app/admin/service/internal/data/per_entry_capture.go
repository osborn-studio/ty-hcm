// 锁内核原件与用途，按同一版文字生成填表引用，切步和本人签署由上层原单事务完成。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryCapture 本人和代录的整单资料。授权、真实性声明或代录证据与返回值须同事务持久化。
type EntryCapture struct {
	Store   SecretRepo      // 已选账套授权的企业资料库
	Command *ent.HcmCommand // 已受理的写入命令
	Form    per.EntryForm   `json:"-"` // 只在本次办理使用
	Format  per.EntryFormat // 核准属地及证件规则
}

// Seal 封存本次完整提交。局部保存和已在用的共用资料不能借本方法重写。
func (q EntryCapture) Seal(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket) ([]byte, error) {
	if tx == nil || !q.authorized(doc) {
		return nil, roles.ErrForbidden
	}
	if err := q.ready(doc.TenantID); err != nil {
		return nil, err
	}
	files, form, err := pictures(doc)
	if err != nil {
		return nil, err
	}
	// 证件和卡照都必须在原单当前可用，不能只检查页面上的照片编号。
	if err = q.checkFiles(ctx, tx, doc, files); err != nil {
		return nil, err
	}
	values, err := q.write(ctx, tx, doc)
	if err != nil {
		return nil, err
	}
	return values.freeze(doc, q.Form, form)
}

// ready 缺少密钥、保留判定或属地规则不是用户填错。
func (q EntryCapture) ready(tenant int64) error {
	if q.Format.Phone == nil || q.Form.Document != "ID" && q.Format.Document == nil {
		return errSecretFault
	}
	if err := q.Store.EntryMaterials(tenant, "NAME", "ID", "CARD", "PHONE", "ASSET"); err != nil {
		return err
	}
	if err := q.Form.Check(q.Format); err != nil {
		return roles.ErrInvalid
	}
	return nil
}

// authorized 只认同一账套、原单及当前修订已核实的写入指令。
func (q EntryCapture) authorized(doc *ent.HcmPerDocket) bool {
	k := q.Command
	if doc == nil || doc.Kind != "ENTRY" || k == nil || k.ID <= 0 || k.BookID == nil || k.Outcome != "COMPLETED" {
		return false
	}
	if k.TenantID != doc.TenantID || *k.BookID != doc.BookID || k.ObjectKey != fmt.Sprintf("case:%d", doc.CaseID) || k.ResultRef != fmt.Sprint(doc.RevisionID) {
		return false
	}
	return q.mayRewrite(doc)
}

// mayRewrite 完整重录按原单可写清单收紧，已有共用只读字段时改走逐项补交。
func (q EntryCapture) mayRewrite(doc *ent.HcmPerDocket) bool {
	k := q.Command
	var allowed []string
	if json.Unmarshal(doc.AllowedFields, &allowed) != nil || !allCaptureFields(allowed) {
		return false
	}
	if doc.FillMode == "SELF" {
		return doc.Stage == "FILL" && k.ActionCode == "PER_ENTRY_SUBMIT" && k.ActorKey == doc.SubjectKey
	}
	return doc.FillMode == "PROXY" && doc.Stage == "VERIFY" && k.ActionCode == "PER_PROXY_EDIT" && k.ActorKey != doc.SubjectKey
}

// allCaptureFields 同时覆盖文本和原件，未授的字段禁止借完整提交改写。
func allCaptureFields(allowed []string) bool {
	for _, field := range []string{"name", "phone", "identity.kind", "identity.number", "identity.photo", "bank.name", "bank.holder", "bank.number", "bank.photo"} {
		if !slices.Contains(allowed, field) {
			return false
		}
	}
	return true
}

// checkFiles 同一原单一次锁定全部原件、单人密文和用途版本，过期、撤用和混件都拒绝。
func (q EntryCapture) checkFiles(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, files entryPictures) error {
	set := q.Form.Proof
	set.Files = slices.Concat(set.Files, q.Form.Photos)
	assets, secrets, err := files.match(set.Files)
	if err != nil {
		return err
	}
	frame := viewFrame{Tx: tx, grant: per.ViewGrant{Route: per.ViewRoute{Tenant: doc.TenantID, Book: doc.BookID, Case: doc.CaseID}}}
	rows, err := frame.lockRows(ctx, assets, secrets)
	if err != nil {
		return roles.ErrConflict
	}
	return q.liveFiles(ctx, tx, doc, entryAssets{set, rows})
}

// match 同一次提交不接收其他槽位或过期图片。
func (files entryPictures) match(submitted []per.Original) ([]int64, []int64, error) {
	var assets, secrets []int64
	for _, f := range submitted {
		if !files.contains(f) {
			return nil, nil, roles.ErrConflict
		}
		assets = append(assets, f.ID)
		secrets = append(secrets, f.Secret)
	}
	return assets, secrets, nil
}

// entryAssets 本单提交时一次锁定的原件、引用和待查用途。
type entryAssets struct {
	set  per.OriginalSet // 证件与卡照
	rows viewRows        // 锁内取得的密文身份
}

// liveFiles 只做锁内复核，不签发任何审批核看凭据。
func (q EntryCapture) liveFiles(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, assets entryAssets) error {
	rows, set := assets.rows, assets.set
	var err error
	rows.uses, err = q.Store.Uses.readable(ctx, tx, rows.links())
	if err != nil {
		return err
	}
	if !rows.complete(ctx, doc, set) {
		return roles.ErrConflict
	}
	return nil
}

// contains 核到本单当前槽位，不能借另一版、同名文件或另一份许可提交。
func (files entryPictures) contains(f per.Original) bool {
	for _, current := range files {
		if current == f {
			return true
		}
	}
	return false
}

// captureValues 每项保留稳定身份和实际使用份额，不持有原文。
type captureValues struct {
	name, phone, document, card Comparison // 已审核的逐项受控依据
}

// write 每种资料独立密封。证件标记只从规范化后的完整号码生成。
func (q EntryCapture) write(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket) (captureValues, error) {
	var v captureValues
	f := q.Form
	seal := func(item, kind string, body []byte) (Comparison, error) {
		defer clear(body)
		u := issuedUse(doc, q.Command.ID, item)
		ref, err := q.Store.Write(ctx, tx, SecretWrite{Use: u, Item: item, Kind: kind, Plain: body})
		return Comparison{Value: ref.Freeze(), Scope: u.Scope}, err
	}
	// 身份证末位统一采用大写，其他证件保持上游核准种类的原文。
	if f.Document == "ID" {
		f.Number = strings.ToUpper(f.Number)
	}
	if err := v.sealIdentity(f, seal); err != nil {
		return captureValues{}, err
	}
	body, err := json.Marshal(map[string]string{"name": f.Bank, "number": strings.ReplaceAll(f.Card, " ", "")})
	if err != nil {
		return captureValues{}, errSecret
	}
	v.card, err = seal("CARD", "", body)
	return v, err
}

// sealIdentity 一项失败即终止，已写密文及用途随命令一起回滚。
func (v *captureValues) sealIdentity(f per.EntryForm, seal func(string, string, []byte) (Comparison, error)) error {
	var err error
	if v.name, err = seal("NAME", "", []byte(f.Name)); err != nil {
		return err
	}
	if v.phone, err = seal("PHONE", "", []byte(f.Phone)); err != nil {
		return err
	}
	v.document, err = seal("ID", f.Document, []byte(f.Number))
	return err
}
