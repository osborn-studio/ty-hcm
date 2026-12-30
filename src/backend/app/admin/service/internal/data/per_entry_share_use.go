// 在职员工第二次入职只为本单登记四项共用资料的用途，不搬用原单照片。
package data

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/data/ent/predicate"
	"go-wind-admin/app/admin/service/internal/roles"
)

// sharedIssue 已核归属的在职人员、当前单据和本次发生变化的只读引用。
type sharedIssue struct {
	doc     *ent.HcmPerDocket // 当前办理单
	form    *EntryForm        // 锁内读到的资料版次
	at      time.Time         // 实际授权时刻
	changed map[string]int64  // 只包含需要重新确认的资料项
}

// authorize 不给预登记、普通新员工及未核身份的原单新增资料使用权。
func (k sharedIssue) authorize(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerProfile) error {
	if k.doc.PersonID == nil || k.form.Content.Offer <= 0 {
		return nil
	}
	selected := make(map[int64]*ent.HcmPerProfile)
	for _, r := range rows {
		keys := sharedKeys(r.FieldCode)
		if len(keys) > 0 && r.SecretID != nil && k.changed[keys[0]] == *r.SecretID {
			selected[*r.SecretID] = r
		}
	}
	// 每张卡和每份证件各使用一个整体版本。
	return k.link(ctx, tx, selected)
}

// link 原密文须仍归本人，且有尚在使用这一版本的实际工作。
func (k sharedIssue) link(ctx context.Context, tx *ent.Tx, selected map[int64]*ent.HcmPerProfile) error {
	ids := slices.Sorted(maps.Keys(selected))
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(k.doc.TenantID), s.IDIn(ids...), s.PersonID(*k.doc.PersonID),
		s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil()).Order(s.ByID()).ForUpdate().
		Select(s.FieldID, s.FieldTenantID, s.FieldUID, s.FieldItem, s.FieldMarker).All(ctx)
	if err != nil {
		return err
	}
	if len(rows) != len(ids) || len(ids) == 0 {
		return roles.ErrConflict
	}
	if err = k.activeUses(ctx, tx, selected); err != nil {
		return err
	}
	// 只传递不变定位，不取密文正文。
	if err = k.document(ctx, tx, rows); err != nil {
		return err
	}
	return k.retain(ctx, tx, selected, rows)
}

// activeUses 已撤用或清除的旧卡不能由新原单恢复。
func (k sharedIssue) activeUses(ctx context.Context, tx *ent.Tx, selected map[int64]*ent.HcmPerProfile) error {
	jobs, err := LockProfileWorks(ctx, tx, ProfileWorkQuery{Tenant: k.doc.TenantID, Person: *k.doc.PersonID, At: k.at})
	if err != nil {
		return err
	}
	ids := make([]int64, 0, len(jobs))
	for _, j := range jobs {
		ids = append(ids, j.Work)
	}
	rows, err := tx.HcmPerRetention.Query().Where(u.TenantID(k.doc.TenantID), u.EmploymentIDIn(ids...), u.ProfileIDNotNil(),
		u.State("OPEN"), u.ClosedAtIsNil()).Order(u.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	return verifySharedUses(rows, selected)
}

// verifySharedUses 按资料版本与密文双重核对，原工作已经结束的用途不能证明当前有效。
func verifySharedUses(rows []*ent.HcmPerRetention, selected map[int64]*ent.HcmPerProfile) error {
	seen := map[int64]bool{}
	for _, r := range rows {
		if v := selected[r.SecretID]; v != nil && v.ID == *r.ProfileID && usable(r) {
			seen[r.SecretID] = true
		}
	}
	if len(seen) != len(selected) {
		return roles.ErrConflict
	}
	return nil
}

// document 证件类别来自本人已经核准的证件标记，不从上传的照片推断。
func (k sharedIssue) document(ctx context.Context, tx *ent.Tx, rows []*ent.HcmPerSecret) error {
	idx := slices.IndexFunc(rows, func(r *ent.HcmPerSecret) bool { return r.Item == "ID" })
	if idx < 0 {
		return nil
	}
	id := rows[idx]
	if id.Marker == nil {
		return roles.ErrConflict
	}
	original, err := tx.HcmPerIdentifier.Query().Where(i.TenantID(k.doc.TenantID), i.PersonID(*k.doc.PersonID), i.Kind("VERIFIED"),
		i.ValueKey(*id.Marker), i.ReplacedByIsNil(), i.ValidUntilIsNil()).ForShare().Only(ctx)
	if err != nil {
		return err
	}
	// 切换证件种类时沿用原件的标准失效规则。
	f := materialForm{EntryForm: *k.form, row: k.doc}
	f.setDocument(original.Namespace)
	k.form.Content = f.Content
	return nil
}

// retain 共用现值不在新单改写，新照片和本次比对依据按入职修订分别留存。
func (k sharedIssue) retain(ctx context.Context, tx *ent.Tx, selected map[int64]*ent.HcmPerProfile, rows []*ent.HcmPerSecret) error {
	d := k.doc
	// 新用途从实际登记时刻开始，与密文可用性核验同钟；工作及档案版本仍用锁内业务时刻。
	opened := time.Now().UTC()
	bulk := make([]*ent.HcmPerRetentionCreate, 0, len(rows))
	m := EntryMaterials{Write: SelfWrite{Values: map[string]int64{}}}
	for _, row := range rows {
		r := selected[row.ID]
		if r == nil || r.FieldCode != row.Item {
			return roles.ErrConflict
		}
		key := sharedKeys(r.FieldCode)[0]
		if r.FieldCode == "ID" {
			key = "identity.number"
		}
		scope := entryUse(d, 0, "shared/"+key).Scope
		// 复用本人录入的逐项比对代次，不把只读项变为本人新输入。
		m.remember(&k.form.Content, key, reference(row).Freeze(), scope)
		bulk = append(bulk, tx.HcmPerRetention.Create().SetTenantID(d.TenantID).SetSecretID(row.ID).SetBookID(d.BookID).SetCaseID(d.CaseID).
			SetCompanyKey(d.CompanyKey).SetSubjectKey(d.SubjectKey).SetScopeKey(scope).SetState("OPEN").SetFromAt(opened))
	}
	return tx.HcmPerRetention.CreateBulk(bulk...).Exec(ctx)
}

// entrySecrets 本单以外只认本人的四项只读原值。锁定密文后仍逐件查本单使用范围。
func entrySecrets(doc *ent.HcmPerDocket) predicate.HcmPerSecret {
	same := s.CaseID(doc.CaseID)
	// 无论照片属于哪个人，只接受本单实际上传的文件。
	ids := entrySharedIDs(doc)
	if len(ids) == 0 {
		return same
	}
	return s.Or(same, s.And(s.PersonID(*doc.PersonID), s.IDIn(ids...), s.ItemIn("ID", "NAME", "PHONE", "CARD")))
}

// entrySharedIDs 原档只开放本单实际填写的共享引用。
func entrySharedIDs(doc *ent.HcmPerDocket) []int64 {
	var f FormContent
	if doc.PersonID == nil || json.Unmarshal(doc.Form, &f) != nil || f.Revision != doc.RevisionID {
		return nil
	}
	ids := make([]int64, 0, 4)
	for _, key := range []string{"name", "phone", "identity.number", "bank.name"} {
		v := f.Fields[key]
		if v.Source == "SHARED" && v.Ref > 0 && v.Edition > 0 {
			ids = append(ids, v.Ref)
		}
	}
	return ids
}

// comparisonSecrets 比对可以使用本单的只读原值，不能扩大到员工其他申请。
func (t *recognitionTx) comparisonSecrets(ctx context.Context) (predicate.HcmPerSecret, error) {
	if !strings.Contains(t.Input.Scope, "/shared/") {
		return s.CaseID(t.Use.Case), nil
	}
	doc, err := t.HcmPerDocket.Query().Where(d.TenantID(t.Job.Tenant), d.CaseID(t.Use.Case), d.BookID(t.Use.Book),
		d.Kind("ENTRY"), d.SubjectKey(t.Use.Subject), d.CompanyKey(t.Use.Company), d.PersonIDNotNil()).Only(ctx)
	if err != nil {
		return nil, err
	}
	return entrySecrets(doc), nil
}

// bindLegacyShare 只修复有本单独立用途的历史空修订，不给旧引用新增授权。
func (k reviewDocket) bindLegacyShare(ctx context.Context, tx *ent.Tx, f *EntryForm, at time.Time) error {
	if f.Mode != "SELF" || f.Content.Revision != 0 || f.Content.independentValues() == nil {
		return nil
	}
	// 已送审及终态禁止在读单时修改。
	switch f.Stage {
	case "FILL", "VERIFY", "RETURNED", "SUPPLEMENT":
	default:
		return nil
	}
	if err := k.verifyLegacyShare(ctx, tx, f.Content); err != nil {
		return err
	}
	f.Content.Revision = f.Target.Revision
	return k.refreshShared(ctx, tx, f, EntryReviewCommand{Target: f.Target, OwnerEpoch: k.row.OwnerEpoch, At: at})
}

// verifyLegacyShare 只读当前账套、本单、本公司和本修订已有的四类用途。
func (k reviewDocket) verifyLegacyShare(ctx context.Context, tx *ent.Tx, c FormContent) error {
	d := k.row
	scopes, err := c.legacyScopes(d)
	if err != nil {
		return err
	}
	rows, err := tx.HcmPerRetention.Query().Where(u.TenantID(d.TenantID), u.BookID(d.BookID), u.CaseID(d.CaseID),
		u.CompanyKey(d.CompanyKey), u.SubjectKey(d.SubjectKey), u.ScopeKeyIn(slices.Collect(maps.Keys(scopes))...),
		u.State("OPEN"), u.ClosedAtIsNil()).Order(u.ByID()).ForShare().All(ctx)
	if err != nil {
		return err
	}
	// 各项目须分别命中原密文，不借用同一人的另一张单。
	for _, r := range rows {
		if scopes[r.ScopeKey] == r.SecretID && usable(r) {
			delete(scopes, r.ScopeKey)
		}
	}
	if len(scopes) != 0 {
		return roles.ErrConflict
	}
	return nil
}

// legacyScopes 证件种类和号码、开户行和卡号须成对绑定同一份资料。
func (c FormContent) legacyScopes(d *ent.HcmPerDocket) (map[string]int64, error) {
	scopes := map[string]int64{}
	for key, v := range c.Fields {
		if v.Source != "SHARED" {
			continue
		}
		if d.PersonID == nil || !sharedField(key) || v.Ref <= 0 || v.Edition <= 0 {
			return nil, roles.ErrConflict
		}
		field, _ := entrySecretScope(key)
		if key == "identity.kind" {
			field = "identity.number"
		}
		// 同项两个字段不能沿用不同版次。
		if c.Fields[field] != v {
			return nil, roles.ErrConflict
		}
		scopes[entryUse(d, 0, "shared/"+field).Scope] = v.Ref
	}
	return scopes, nil
}
