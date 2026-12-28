// 姓名更正本人单独交付的证件只用于本修订同名核证，不能用改名证明或旧档代替。
package data

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// NameDocumentWrite 当前经办人和本人工作从同一受控事务取得。
type NameDocumentWrite struct {
	Document *api.NameDocument `json:"-"` // 本人新证件原图
	Case     int64             // 姓名更正单
	Work     int64             // 原单主工作
	Command  int64             // 受理命令
	Actor    flow.Actor        // 实际经办
	At       time.Time         // 受理时刻
}

// SaveNameDocument 按本人现行证件类型校验新交的整张双面照或其他证件资料页。
func (r SecretRepo) SaveNameDocument(ctx context.Context, tx *ent.Tx, in NameDocumentWrite) error {
	doc, err := tx.HcmPerDocket.Query().Where(d.CaseID(in.Case), d.Kind("IDENTITY"), d.PersonIDNotNil(), d.OwnerBindingID(in.Actor.BindingID), d.OwnerMember(int64(in.Actor.MemberID))).Only(ctx)
	if err != nil || doc.TenantID != int64(r.Session.TenantID) || doc.BookID != r.Session.BookID || in.Work <= 0 {
		return roles.ErrConflict
	}
	kind, _, err := profileDocumentMarker(ctx, tx, doc.TenantID, *doc.PersonID)
	if err != nil {
		return err
	}
	// 新证独立建件，普通证明即使同为图片也不能取代。
	file, err := in.write(ctx, tx, nameDocumentTarget{doc, kind, r})
	if err != nil {
		return err
	}
	return in.bind(ctx, tx, doc, file)
}

// nameDocumentTarget 本次核对唯一原单及服务端核定的证件类型。
type nameDocumentTarget struct {
	doc   *ent.HcmPerDocket // 现行原单
	kind  string            // 现行证件
	store SecretRepo        // 本企业仓储
}

// write 只接受验真后的证件图片，按实际格式归档。
func (in NameDocumentWrite) write(ctx context.Context, tx *ent.Tx, target nameDocumentTarget) (per.Original, error) {
	v, doc := in.Document, target.doc
	category := "ID_INFO"
	if target.kind == "CN_ID" || target.kind == "ID" {
		category = "ID_BOTH"
	}
	if v == nil || v.Category != category || v.Extension != "png" && v.Extension != "jpeg" && v.Extension != "jpg" {
		return per.Original{}, roles.ErrInvalid
	}
	ext, err := per.CheckMaterial("document."+v.Extension, v.Content)
	if err != nil {
		return per.Original{}, roles.ErrInvalid
	}
	// 沿用主工作的真实期限，并将本次原件限定在该更正单。
	use := SecretUse{Tenant: doc.TenantID, Book: doc.BookID, Command: in.Command, Case: doc.CaseID, Person: *doc.PersonID, Employment: in.Work,
		Company: doc.CompanyKey, Subject: doc.SubjectKey, Scope: fmt.Sprintf("identity/name/%d", doc.RevisionID)}
	ref, err := target.store.Write(ctx, tx, SecretWrite{Use: use, Item: "ASSET", Plain: v.Content})
	if err != nil {
		return per.Original{}, err
	}
	return in.asset(ctx, tx, ref, nameAssetSlot{ext, use.Scope})
}

// nameAssetSlot 已核格式及稳定用途。
type nameAssetSlot struct {
	extension string // 实际图片格式
	scope     string // 更正稿用途
}

// asset 只记录受控槽位，不保存请求文件名和原文。
func (in NameDocumentWrite) asset(ctx context.Context, tx *ent.Tx, ref SecretRef, slot nameAssetSlot) (per.Original, error) {
	v := in.Document
	fields, err := json.Marshal(map[string]string{"category": v.Category, "extension": slot.extension})
	if err != nil {
		return per.Original{}, err
	}
	row, err := tx.HcmPerAsset.Create().SetTenantID(ref.Tenant).SetSecretID(ref.ID).SetCategory(v.Category).SetSeq(1).SetEdition(1).
		SetFieldSet(fields).SetFirstAt(in.At).SetSizeBytes(int64(len(v.Content))).Save(ctx)
	if err != nil {
		return per.Original{}, err
	}
	return per.Original{ID: row.ID, Secret: ref.ID, UID: ref.UID, Category: v.Category, Edition: 1, Scope: slot.scope}, nil
}

// bind 独立证据不进入姓名更正的审批载荷，后补件也不得覆盖前一版。
func (in NameDocumentWrite) bind(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, file per.Original) error {
	raw, err := json.Marshal(file)
	if err != nil {
		return err
	}
	a := in.Actor
	return tx.HcmPerEvidence.Create().SetTenantID(doc.TenantID).SetBookID(doc.BookID).SetRevisionID(doc.RevisionID).SetCommandID(in.Command).
		SetEventKey("NAME_DOCUMENT").SetEdition(in.Command).SetMemberID(int64(a.MemberID)).SetBindingID(a.BindingID).SetActorKey(a.PersonKey).
		SetBasis(raw).SetDigest(sumText(raw)).Exec(ctx)
}

// errNameDocumentMissing 仅确实未交件时向获权核对人提示退补，读件故障不能冒充未交。
var errNameDocumentMissing = errors.New("本人新证件待补交")

// profileNameDocument 只取本稿最新本人证件，再由公共查阅流程核期并逐件复验。
func profileNameDocument(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket) ([]per.Original, error) {
	proof, err := tx.HcmPerEvidence.Query().Where(ev.TenantID(doc.TenantID), ev.BookID(doc.BookID), ev.RevisionID(doc.RevisionID),
		ev.EventKey("NAME_DOCUMENT")).Order(ent.Desc(ev.FieldID)).First(ctx)
	if ent.IsNotFound(err) {
		return nil, errNameDocumentMissing
	}
	if err != nil {
		return nil, roles.ErrConflict
	}
	// 证件定位必须属于同一修订，不能借用一般姓名证明。
	var file per.Original
	if json.Unmarshal(proof.Basis, &file) != nil || file.Scope != fmt.Sprintf("identity/name/%d", doc.RevisionID) || !per.IdentityCategory(file.Category) {
		return nil, roles.ErrConflict
	}
	raw, err := json.Marshal(file)
	if err != nil || sumText(raw) != proof.Digest {
		return nil, roles.ErrConflict
	}
	return []per.Original{file}, nil
}

// nameDocumentSubject 更正修订按门店审批，证件用途须精确绑定该稿。
func nameDocumentSubject(v *ent.HcmPerRetention, doc *ent.HcmPerDocket, rev *ent.HcmRevision) bool {
	return doc.Kind == "IDENTITY" && rev.FormKey == "profile" && doc.OrgID > 0 && rev.SubjectKey != nil &&
		*rev.SubjectKey == fmt.Sprint(doc.OrgID) && v.ScopeKey == fmt.Sprintf("identity/name/%d", doc.RevisionID) &&
		v.EmploymentID != nil && doc.PersonID != nil
}

// nameDocumentOwner 姓名更正未在原单登记工作，只在本件计期时以原用途补齐，仍按真实工作核人核公司。
func (f *retentionBatch) nameDocumentOwner(v *ent.HcmPerRetention, doc *ent.HcmPerDocket) *ent.HcmPerDocket {
	if doc == nil || doc.Kind != "IDENTITY" || doc.EmploymentID != nil {
		return doc
	}
	rev := f.revisions[doc.RevisionID]
	if rev == nil || !nameDocumentSubject(v, doc, rev) {
		return doc
	}
	copy := *doc
	copy.EmploymentID = v.EmploymentID
	return &copy
}
