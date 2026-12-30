// 退回、撤回只为原单仍可使用的资料登记新修订用途，原件、资料及清除时限不改变。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// RevisedEntryForm 调用方在同一原单内持锁建立后继，旧稿和每份材料仍归旧修订。
func RevisedEntryForm(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, next *ent.HcmRevision) ([]byte, error) {
	if tx == nil || next == nil || d == nil || d.Kind != "ENTRY" || next.FormKey != "entry" || !viewID(next.PreviousID, d.RevisionID) || next.CaseID != d.CaseID || next.BookID != d.BookID || next.TenantID != d.TenantID {
		return nil, roles.ErrConflict
	}
	return revisionForm(ctx, tx, d, next.ID)
}

// revisionForm 附件与密文沿用原有编号，更新时只补充使用范围。
func revisionForm(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, nextID int64) ([]byte, error) {
	var source struct{ Revision int64 }
	if json.Unmarshal(d.Form, &source) != nil {
		return nil, roles.ErrInvalid
	}
	// 未登记版号的原始草稿没有材料版本，继续沿用原来的识别方式。
	if source.Revision == 0 {
		return d.Form, nil
	}
	f, err := decodeForm(d)
	if err != nil {
		return nil, err
	}
	// 本稿中一件材料可被多项比对使用，先合并引用再整批登记。
	k := revisionUses{from: fmt.Sprintf("entry/%d/", d.RevisionID), to: fmt.Sprintf("entry/%d/", nextID), wanted: map[string]int64{}}
	if err = k.register(d, &f.Content); err != nil {
		return nil, err
	}
	if err = k.retain(ctx, tx, d); err != nil {
		return nil, err
	}
	f.Content.Revision = nextID
	return carryReviews(ctx, tx, d, f.Content)
}

// SameEntryDeclaration 比较声明覆盖的本人资料和整套原件。仅允许修订用途前缀变化，
// 核验结果、用工安排和审批记录不属于本人的填写内容。
func SameEntryDeclaration(a *ent.HcmPerEvidence, f FormContent) bool {
	var old FormContent
	if json.Unmarshal(a.Basis, &old) != nil || old.Revision != a.RevisionID || old.Truth != f.Truth || f.Truth <= 0 || len(old.Returns)+len(f.Returns) != 0 {
		return false
	}
	k := revisionUses{from: fmt.Sprintf("entry/%d/", old.Revision), to: fmt.Sprintf("entry/%d/", f.Revision), wanted: map[string]int64{}}
	if k.rebind(&old) != nil || !maps.Equal(old.Fields, f.Fields) {
		return false
	}
	// 单张卡与证件的当前全部槽位都必须仍是同一件、同一版和同一受控引用。
	return reflect.DeepEqual(old.Originals, f.Originals) && reflect.DeepEqual(old.Card, f.Card) &&
		reflect.DeepEqual(old.Pictures, f.Pictures) && reflect.DeepEqual(old.Cards, f.Cards) && reflect.DeepEqual(old.Comparisons, f.Comparisons)
}

// revisionUses 只映射旧表单中当前仍在使用的原件和字段，旧版历史不重挂。
type revisionUses struct {
	from   string           // 旧修订的用途前缀
	to     string           // 新修订的用途前缀
	wanted map[string]int64 // 旧用途对应的受控密文
}

// rebind 原稿授权不得跨修订借用，按本稿实际的各个字段重建。
func (k revisionUses) rebind(c *FormContent) error {
	if err := k.fields(c.Fields); err != nil {
		return err
	}
	// 原件按槽位记录，不能只替换身份证的第一张照片。
	for i := range c.Originals.Files {
		if err := k.original(&c.Originals.Files[i]); err != nil {
			return err
		}
	}
	if c.Card.ID > 0 {
		if err := k.original(&c.Card); err != nil {
			return err
		}
	}
	return k.comparisons(c)
}

// sharedUses 手机等非照片字段也有本单独立的共用份额。退回后仍沿原截止，不从他司重新借权。
func (k revisionUses) sharedUses(d *ent.HcmPerDocket, c FormContent) error {
	scopes, err := c.legacyScopes(d)
	if err != nil {
		return err
	}
	for scope, ref := range scopes {
		if _, err := k.add(scope, ref); err != nil {
			return err
		}
	}
	return nil
}

// fields 共用资料由员工档案独立管理，整卡只对一份密文建立用途。
func (k revisionUses) fields(values map[string]FormValue) error {
	for key, v := range values {
		if v.Source == "SHARED" || key == "identity.photo" || key == "bank.photo" {
			continue
		}
		if key == "bank.number" {
			key = "bank.name"
		}
		if _, err := k.add(k.from+key, v.Ref); err != nil {
			return err
		}
	}
	return nil
}

// comparisons 未变的原值可沿用，识别任务仍须以新修订、新用途重新取得资格。
func (k revisionUses) comparisons(c *FormContent) error {
	for field, comparison := range c.Comparisons {
		if comparison.Value.ID == 0 {
			continue
		}
		scope, err := k.add(comparison.Scope, comparison.Value.ID)
		if err != nil {
			return err
		}
		comparison.Scope = scope
		c.Comparisons[field] = comparison
	}
	return nil
}

// original 限原修订中有绑定的材料，保留原件号、槽位和版号。
func (k revisionUses) original(file *per.Original) error {
	scope, err := k.add(file.Scope, file.Secret)
	if err != nil {
		return err
	}
	file.Scope = scope
	return nil
}

// add 同一业务用途不能指向两份原件，防止拼接两个历史版本。
func (k revisionUses) add(scope string, id int64) (string, error) {
	suffix, found := strings.CutPrefix(scope, k.from)
	if !found || suffix == "" || id <= 0 || k.wanted[scope] != 0 && k.wanted[scope] != id {
		return "", roles.ErrConflict
	}
	k.wanted[scope] = id
	return k.to + suffix, nil
}

// retain 只认当前原单、公司和登记人的未清密文，任何一份旧用途失效都回滚换版。
func (k revisionUses) retain(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) error {
	if len(k.wanted) == 0 {
		return nil
	}
	ids := slices.Compact(slices.Sorted(maps.Values(k.wanted)))
	current, err := tx.HcmPerSecret.Query().Where(s.TenantID(d.TenantID), entrySecrets(d), s.IDIn(ids...), s.EraseEpoch(0),
		s.EraseState("OPEN"), s.PurgedAtIsNil(), s.CipherNotNil()).Order(s.ByID()).ForUpdate().IDs(ctx)
	if err != nil {
		return err
	}
	if !slices.Equal(ids, current) {
		return roles.ErrConflict
	}
	// 仅选本版仍在使用的资料，不能把同单已换版的失效照片一起复制过去。
	rows, err := tx.HcmPerRetention.Query().Where(u.TenantID(d.TenantID), u.BookID(d.BookID), u.CaseID(d.CaseID), u.CompanyKey(d.CompanyKey),
		u.SubjectKey(d.SubjectKey), u.SecretIDIn(ids...), u.ScopeKeyIn(slices.Sorted(maps.Keys(k.wanted))...), u.State("OPEN"), u.ClosedAtIsNil()).Order(u.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	return k.createUses(ctx, tx, rows)
}

// createUses 批量新增当前资料的修订关联，不重启期限、不读取或再密封正文。
func (k revisionUses) createUses(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerRetention) error {
	if len(rows) != len(k.wanted) {
		return roles.ErrConflict
	}
	builders := make([]*ent.HcmPerRetentionCreate, 0, len(rows))
	for _, row := range rows {
		if k.wanted[row.ScopeKey] != row.SecretID || !usable(row) || row.ProfileID != nil || row.EmploymentID != nil {
			return roles.ErrConflict
		}
		delete(k.wanted, row.ScopeKey)
		targetGuard(tx, row)
		// 复制的是同一原单的使用依据，旧关联与旧期限均不能更改。
		b := tx.HcmPerRetention.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetCaseID(*row.CaseID).SetSubjectKey(*row.SubjectKey).
			SetCompanyKey(*row.CompanyKey).SetScopeKey(k.to + strings.TrimPrefix(row.ScopeKey, k.from)).SetSecretID(row.SecretID).
			SetFromAt(row.FromAt).SetNillableUseUntil(row.UseUntil).SetNillableDueAt(row.DueAt).SetState("OPEN")
		builders = append(builders, b)
	}
	return tx.HcmPerRetention.CreateBulk(builders...).Exec(ctx)
}

// register 只为真实修订登记共用资料，比较声明时不建立新用途。
func (k revisionUses) register(d *ent.HcmPerDocket, c *FormContent) error {
	if err := k.sharedUses(d, *c); err != nil {
		return err
	}
	return k.rebind(c)
}
