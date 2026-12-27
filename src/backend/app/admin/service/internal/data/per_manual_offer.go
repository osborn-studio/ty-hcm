// 手工发起在已验权、已受理的同一事务内登记原单和用工安排。
package data

import (
	"context"
	"encoding/json"
	"fmt"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// ManualOffer 仅由经办服务以锁内授权范围、工资组及岗位选择构造。
type ManualOffer struct {
	Store    SecretRepo     // 当前企业的资料仓储
	Position IssuePosition  // 获权的有效上级与岗位
	Terms    per.IssueTerms `json:"-"` // 不进入回执或普通快照
}

// Issue 发起前已取企业锁。本步任意失败必须让外层命令整体回滚。
func (v ManualOffer) Issue(ctx context.Context, tx *ent.Tx, q perstore.DocketIssue) (*ent.HcmPerDocket, error) {
	day, err := v.prepareDay(ctx, tx, &q)
	if err != nil {
		return nil, err
	}
	// 原单在办和受控安排沿用同一到岗日，任一步失败均撤回草稿补写。
	doc, err := q.Open(ctx, tx)
	if err != nil {
		return nil, err
	}
	use := issuedUse(doc, q.Command.ID, "OFFER")
	ref, err := v.Seal(ctx, tx, use)
	if err != nil {
		return nil, err
	}
	// 仅在安排及岗位校验通过后绑定生效日。
	doc.EffectiveOn = &day
	next, err := v.bind(ctx, tx, doc, ref)
	if err != nil {
		return nil, err
	}
	return next, entryAudit(ctx, tx, q.Command, next)
}

// bind 既有原单仅追加安排引用，保留首发登记和核实版本。
func (v ManualOffer) bind(ctx context.Context, tx *ent.Tx, doc *ent.HcmPerDocket, ref SecretRef) (*ent.HcmPerDocket, error) {
	raw, err := addOffer(doc, ref)
	if err != nil {
		return nil, err
	}
	if v.Position.Store != doc.OrgID || doc.EffectiveOn == nil {
		return nil, roles.ErrInvalid
	}
	return tx.HcmPerDocket.UpdateOne(doc).Where(d.Version(doc.Version), d.Stage("FILL")).SetForm(raw).SetEffectiveOn(*doc.EffectiveOn).AddVersion(1).Save(ctx)
}

// issuedUse 使用命令与原单共同定位，登记主体与公司只能从锁内原单取得。
func issuedUse(doc *ent.HcmPerDocket, command int64, item string) SecretUse {
	use := SecretUse{Tenant: doc.TenantID, Book: doc.BookID, Command: command, Case: doc.CaseID, Company: doc.CompanyKey, Subject: doc.SubjectKey,
		Scope: fmt.Sprintf("ENTRY/%d/%s/%d", doc.RevisionID, item, command)}
	if doc.PersonID != nil {
		use.Person = *doc.PersonID
	}
	return use
}

// Seal 在原单所属企业、账套和本人范围内重算岗位。开户可在同一事务直接取其引用。
func (v ManualOffer) Seal(ctx context.Context, tx *ent.Tx, u SecretUse) (SecretRef, error) {
	p := v.Position
	if u.Case <= 0 || u.Tenant != p.Tenant || u.Book != p.Book || u.Subject != p.Subject || u.Company != v.Terms.Arrangement.Company {
		return SecretRef{}, roles.ErrForbidden
	}
	a, err := p.Arrange(ctx, tx, v.Terms)
	if err != nil {
		return SecretRef{}, err
	}
	// 不密封候选人集合，也不允许输入自报的部门、地点覆盖实际岗位。
	v.Terms.Arrangement = a
	v.Terms.Suggested, v.Terms.Eligible = nil, nil
	body, err := json.Marshal(v.Terms)
	if err != nil {
		return SecretRef{}, errSecret
	}
	defer clear(body)
	return v.Store.Write(ctx, tx, SecretWrite{Use: u, Item: "OFFER", Plain: body})
}

// addOffer 只允许新发单在当前修订首次挂接受控安排。
func addOffer(doc *ent.HcmPerDocket, ref SecretRef) ([]byte, error) {
	var form map[string]json.RawMessage
	if json.Unmarshal(doc.Form, &form) != nil || form == nil || form["offer"] != nil {
		return nil, roles.ErrConflict
	}
	form["offer"] = json.RawMessage(fmt.Sprintf("%q", fmt.Sprint(ref.ID)))
	form["revision"] = json.RawMessage(fmt.Sprint(doc.RevisionID))
	return json.Marshal(form)
}
