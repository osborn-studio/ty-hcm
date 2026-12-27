// 本人安排沿用 0019 的授权、计期、解密和查阅留证，不开放独立的薪酬原文接口。
package data

import (
	"context"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// Offer 只在新查阅事务调用，当前原单及本人所获授权由资料服务在锁内重查。
func (q EntryReader) Offer(ctx context.Context, store SecretRepo) (per.EntryArrangement, error) {
	if !q.current() {
		return per.EntryArrangement{}, roles.ErrNotFound
	}
	if err := store.EntryMaterials(q.Grant.Tenant, "OFFER"); err != nil {
		return per.EntryArrangement{}, err
	}
	request, err := q.offerRequest(ctx, store.DB)
	if err != nil {
		return per.EntryArrangement{}, entryDenied(err)
	}
	// 先核本人并提交查阅许可，再从密封安排中投影员工可见项。
	store.Session, store.Authorize = q.Actor, q.permitOffer
	raw, err := store.Read(ctx, request)
	if err != nil {
		return per.EntryArrangement{}, err
	}
	defer clear(raw)
	return projectOffer(raw)
}

// projectOffer 只解析获权的本人安排字段，拒绝空的密封载荷。
func projectOffer(raw []byte) (per.EntryArrangement, error) {
	var v struct {
		Arrangement per.EntryArrangement // 不解出工资组、免占说明与内部选择依据
		Currency    string               // 工资组核准币种
		Unit        string               // 核准计薪单位
	}
	if json.Unmarshal(raw, &v) != nil || v.Arrangement.PayAmount == "" || v.Currency == "" || v.Unit == "" {
		return per.EntryArrangement{}, errSecret
	}
	// 旧密文的单位和币种仅在顶层，始终以发单时的核准项为准。
	v.Arrangement.PayUnit, v.Arrangement.Currency = v.Unit, v.Currency
	return v.Arrangement, nil
}

// offerRequest 锁前只查原单和不可变定位，不按姓名或证件号搜其他人的资料。
func (q EntryReader) offerRequest(ctx context.Context, db *ent.Client) (SecretRead, error) {
	a, p := q.Access, q.Page
	doc, err := db.HcmPerDocket.Query().Where(d.TenantID(a.TenantID), d.BookID(a.BookID), d.CaseID(p.Case), d.RevisionID(p.Revision),
		d.Version(p.Version), d.FillEpoch(p.FillEpoch), d.OwnerEpoch(p.OwnerEpoch), d.SubjectKey(q.Grant.Root)).Only(ctx)
	if err != nil {
		return SecretRead{}, err
	}
	id := q.visibleOffer(doc)
	if id <= 0 {
		return SecretRead{}, roles.ErrNotFound
	}
	// 只取本原单的密文身份与可变行版，换钥后使用新的实际行版。
	row, err := db.HcmPerSecret.Query().Where(s.ID(id), s.TenantID(doc.TenantID), s.CaseID(doc.CaseID), s.Item("OFFER")).
		Select(s.FieldID, s.FieldItem, s.FieldTenantID, s.FieldVersion, s.FieldUID).Only(ctx)
	if err != nil {
		return SecretRead{}, err
	}
	use, err := offerUse(ctx, db, doc, id)
	if err != nil {
		return SecretRead{}, err
	}
	return SecretRead{Ref: reference(row), Scope: use.ScopeKey, User: a.UserID, Binding: *a.BindingID, Book: a.BookID, Purpose: "DETAIL"}, nil
}

// visibleOffer 已取消、未发出及其他主体的单据不返回安排。
func (q EntryReader) visibleOffer(doc *ent.HcmPerDocket) int64 {
	v := per.DeskCase{Tenant: doc.TenantID, Subject: doc.SubjectKey, Kind: doc.Kind, Business: "PER", Stage: doc.Stage}
	entry, ok := v.MyEntry(q.Grant)
	if !ok || entry.Arrangement == nil || !q.forEntry(doc) {
		return 0
	}
	var refs struct {
		Offer int64 `json:"offer,string"` // 已核安排
	}
	if json.Unmarshal(doc.Form, &refs) != nil {
		return 0
	}
	return refs.Offer
}

// offerUse 只能读取本次单据给本人保留的独立用途。
func offerUse(ctx context.Context, db *ent.Client, doc *ent.HcmPerDocket, id int64) (*ent.HcmPerRetention, error) {
	return db.HcmPerRetention.Query().Where(u.TenantID(doc.TenantID), u.BookID(doc.BookID), u.CaseID(doc.CaseID), u.SubjectKey(doc.SubjectKey),
		u.CompanyKey(doc.CompanyKey), u.SecretID(id), u.State("OPEN"), u.ClosedAtIsNil()).Only(ctx)
}

// permitOffer 已由 0019 取得人员和原单锁，授权回调不得重取上层锁。
func (q EntryReader) permitOffer(ctx context.Context, tx *ent.Tx, r SecretRead) (string, error) {
	doc, err := q.Page.current(ctx, tx, q.Actor)
	if err != nil {
		return "", err
	}
	if q.visibleOffer(doc) != r.Ref.ID || r.Ref.Item != "OFFER" || r.Purpose != "DETAIL" || r.User != q.Access.UserID || r.Binding != *q.Access.BindingID {
		return "", roles.ErrNotFound
	}
	if err = q.authorize(ctx, tx); err != nil {
		return "", err
	}
	// 将本次原单、入口和实际使用份额一起绑定到查阅登记。
	use, err := offerUse(ctx, tx.Client(), doc, r.Ref.ID)
	if err != nil || use.ScopeKey != r.Scope {
		return "", roles.ErrNotFound
	}
	scope := fmt.Sprintf("ENTRY/%d/%d/%d/%d/%d/%d", doc.ID, doc.Version, q.Access.ID, q.Access.Version, use.ID, use.Version)
	return sumText([]byte(scope)), nil
}
