// 重开只从原办理稿与当前共用版提取资料，锁定密文后按全部使用份额重新判定期限。
package data

import (
	"context"
	"encoding/json"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"maps"
	"slices"
	"time"
)

// ReissueMaterials 锁内读取与独立复制共用一组位置，不接受外部传入引用。
type ReissueMaterials struct {
	Store    SecretRepo                     // 原单所属企业
	Doc      *ent.HcmPerDocket              // 当前结束稿
	Matrix   per.FieldMatrix                // 当前办理列与本人列
	At       time.Time                      // 受理事务的锁内时刻
	root     int64                          // 已核实的当前人员归属
	Shared   bool                           // 其他公司现职
	Changed  bool                           // 现值与旧确认不同
	Values   map[string]FormValue           // 允许重用的资料
	Until    map[string]time.Time           // 各项实际可用上界
	Target   *ent.HcmPerDocket              // 同事务新单
	Command  int64                          // 重开命令
	original FormContent                    // 旧字段版
	assets   map[int64]*ent.HcmPerAsset     // 仍有效的原件
	secrets  map[int64]*ent.HcmPerSecret    // 本次锁定的版本
	uses     map[int64]*ent.HcmPerRetention // 当前匹配的获准份额
	profiles map[int64]int64                // 共用密文的本次现值行
	works    map[int64]bool                 // 本次有效工作范围
}

// ProfileRoot 即使原单尚未关联，仍从核实主体查回后来建立的档案。
func (m *ReissueMaterials) ProfileRoot(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket) (int64, error) {
	id, err := (reviewDocket{row: row}).profileRoot(ctx, tx)
	m.root = id
	return id, err
}

// Read 用工安排由正式读取器按门店及公司检查，缺失其他项目只退回填写。
func (m *ReissueMaterials) Read(ctx context.Context, tx *ent.Tx) error {
	d := m.Doc
	if d == nil || tx == nil || json.Unmarshal(d.Form, &m.original) != nil || m.original.Offer <= 0 || m.original.Revision != 0 && m.original.Revision != d.RevisionID {
		return roles.ErrConflict
	}
	q := EntryCapacity{Doc: d, Offer: m.original.Offer}
	if _, err := q.Approved(ctx, tx, m.Store); err != nil {
		return err
	}
	// 共用范围变化时先替换值，再读取所有实际用途。
	m.Values, m.Until = map[string]FormValue{}, map[string]time.Time{}
	if m.Shared {
		if err := m.current(ctx, tx); err != nil {
			return err
		}
	}
	if err := m.lock(ctx, tx); err != nil {
		return err
	}
	return m.selectFields(tx)
}

// current 只取同一人有效工作当前使用的现行版，不用原件填补已撤销的共用值。
func (m *ReissueMaterials) current(ctx context.Context, tx *ent.Tx) error {
	d := m.Doc
	if m.root <= 0 || m.At.IsZero() {
		return roles.ErrConflict
	}
	q := ProfileWorkQuery{Tenant: d.TenantID, Person: m.root, At: m.At}
	jobs, err := LockProfileWorks(ctx, tx, q)
	if err != nil {
		return err
	}
	// 仅允许已核在职工作的现值份额。
	m.works = map[int64]bool{}
	for _, j := range jobs {
		m.works[j.Work] = true
	}
	rows, err := tx.HcmPerProfile.Query().Where(p.TenantID(d.TenantID), p.PersonID(q.Person), p.ActiveFromLTE(q.At),
		p.Or(p.ActiveUntilIsNil(), p.ActiveUntilGT(q.At))).Order(p.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	return m.currentFields(rows)
}

// currentFields 共用值由现行整版提供。旧单本身的照片不能顶替其他公司的现职原件。
func (m *ReissueMaterials) currentFields(rows []*ent.HcmPerProfile) error {
	f := EntryForm{Content: FormContent{Fields: map[string]FormValue{}}}
	if _, err := f.currentValues(rows); err != nil {
		return err
	}
	m.profiles = map[int64]int64{}
	for _, row := range rows {
		if row.SecretID != nil {
			m.profiles[*row.SecretID] = row.ID
		}
	}
	m.matchPhotos(f.Content.Fields)
	// 登记表及点名材料不属于共用现值。
	for _, k := range []string{"registration", "materials"} {
		if v, ok := m.original.Fields[k]; ok {
			f.Content.Fields[k] = v
		}
	}
	m.original.Fields = f.Content.Fields
	return nil
}

// matchPhotos 本单文件必须与现行版逐项对应。仅纳入候选，绝不替代后续原件授权。
func (m *ReissueMaterials) matchPhotos(values map[string]FormValue) {
	for k, v := range values {
		m.Changed = m.Changed || m.original.Fields[k] != v
	}
	// 银行和证件分别判定，用途到期只影响该项原件。
	for _, pair := range [][3]string{{"identity.kind", "identity.number", "identity.photo"}, {"bank.name", "bank.number", "bank.photo"}} {
		x, y, key := pair[0], pair[1], pair[2]
		old := m.original.Fields
		if values[x].Ref <= 0 || values[y].Ref <= 0 || old[x] != values[x] || old[y] != values[y] || old[key].Ref <= 0 {
			continue
		}
		if values["name"] != old["name"] {
			continue
		}
		// 同一证卡且姓名相同，仍须在本单下找到未到期的每一面。
		v := old[key]
		v.Source = "SHARED"
		values[key] = v
	}
}

// lock 在同一事务按稳定编号取得全部版本。封存、清除、换版的资料不会重新登记。
func (m *ReissueMaterials) lock(ctx context.Context, tx *ent.Tx) error {
	ids, assetIDs := m.references()
	rows, err := tx.HcmPerAsset.Query().Where(a.TenantID(m.Doc.TenantID), a.IDIn(assetIDs...), a.SupersededAtIsNil()).Order(a.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	m.assets = map[int64]*ent.HcmPerAsset{}
	for _, row := range rows {
		m.assets[row.ID] = row
	}
	return m.lockSecrets(ctx, tx, ids)
}

// references 资料字段保存密文编号，照片字段保存原件编号，分别取键。
func (m *ReissueMaterials) references() ([]int64, []int64) {
	ids := []int64{m.original.Offer}
	for key, v := range m.original.Fields {
		if entryField(key) && key != "identity.photo" && key != "bank.photo" {
			ids = append(ids, v.Ref)
		}
	}
	// 仅取实际需要复制的照片。
	return m.fileKeys(ids)
}

// fileKeys 仅取仍然对应本次现值的原图。
func (m *ReissueMaterials) fileKeys(ids []int64) ([]int64, []int64) {
	var assets []int64
	var files []per.Original
	if m.original.Fields["identity.photo"].Ref > 0 {
		files = slices.Clone(m.original.Originals.Files)
	}
	if m.original.Fields["bank.photo"].Ref > 0 {
		files = append(files, m.original.Card)
	}
	// 只有原件编号和绑定密文同时存在才进入后续核实。
	for _, file := range files {
		if file.ID > 0 {
			ids = append(ids, file.Secret)
			assets = append(assets, file.ID)
		}
	}
	return ids, assets
}

// lockSecrets 持锁到提交，逐份按清除服务的混件和截止判定过滤。
func (m *ReissueMaterials) lockSecrets(ctx context.Context, tx *ent.Tx, ids []int64) error {
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(m.Doc.TenantID), s.IDIn(ids...), s.EraseState("OPEN"), s.EraseEpoch(0),
		s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).Order(s.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	m.secrets = map[int64]*ent.HcmPerSecret{}
	// 密文按稳定顺序成批核对，避免逐字段访问仓储。
	batch := originalBatch{tenant: m.Doc.TenantID}
	links := []SecretLink{}
	for _, row := range rows {
		m.secrets[row.ID] = row
		batch.secrets = append(batch.secrets, row.ID)
		links = append(links, reference(row).Freeze())
	}
	if len(links) == 0 {
		return roles.ErrConflict
	}
	return m.lockUses(ctx, tx, batch, links)
}

// lockUses 缺项或用途不匹配时不得靠另一份尚有效的期限带出。
func (m *ReissueMaterials) lockUses(ctx context.Context, tx *ent.Tx, batch originalBatch, links []SecretLink) error {
	rows, err := lockedUses(ctx, tx, batch.tenant, batch.secrets)
	if err != nil {
		return err
	}
	scopes, err := m.Store.Uses.Scopes(ctx, tx, links)
	if err != nil {
		return err
	}
	// 清除判定必须覆盖全部用途和混件。
	uses, _ := purgeUses(rows)
	decisions, err := m.Store.Uses.Clock.Classify(ctx, tx, uses)
	if err != nil || len(decisions) != len(rows) {
		return errSecret
	}
	for _, k := range links {
		if (k.Item == "ID" || k.Item == "CARD" || k.Item == "READING") && !scopes[k].Covers(k.Item) {
			return errSecret
		}
	}
	return m.collectUses(originalShares(rows, scopes, decisions, links))
}

// collectUses 同一份原单密文出现多个匹配用途时不能任选其一。
func (m *ReissueMaterials) collectUses(rows []*ent.HcmPerRetention) error {
	m.uses = map[int64]*ent.HcmPerRetention{}
	for _, u := range rows {
		if !m.allowedUse(u) {
			continue
		}
		if old := m.uses[u.SecretID]; old != nil && m.profiles[u.SecretID] == 0 {
			return roles.ErrConflict
		}
		m.uses[u.SecretID] = u
	}
	return nil
}

// allowedUse 旧资料必须属于这份原单，共用值须有当前工作对同一资料版的授权。
func (m *ReissueMaterials) allowedUse(u *ent.HcmPerRetention) bool {
	d, row := m.Doc, m.secrets[u.SecretID]
	if row == nil {
		return false
	}
	if id := m.profiles[u.SecretID]; id != 0 {
		return u.ProfileID != nil && *u.ProfileID == id && u.EmploymentID != nil && m.works[*u.EmploymentID]
	}
	return row.CaseID != nil && *row.CaseID == d.CaseID && u.BookID == d.BookID && u.CaseID != nil && *u.CaseID == d.CaseID &&
		u.CompanyKey != nil && *u.CompanyKey == d.CompanyKey && u.SubjectKey != nil && *u.SubjectKey == d.SubjectKey
}

// reissueTypes 每项只能按已核的资料用途带入，其他栏位一概不复制。
var reissueTypes = map[string]string{"offer": "OFFER", "name": "NAME", "phone": "PHONE", "identity.kind": "PROFILE", "identity.number": "ID", "bank.name": "CARD", "bank.number": "CARD", "registration": "PROFILE", "materials": "ASSET"}

// selectFields 先筛普通字段，再按整件检查证件和银行卡照片。
func (m *ReissueMaterials) selectFields(tx *ent.Tx) error {
	if !m.admit(tx, "offer", FormValue{Ref: m.original.Offer, Edition: 1}, "entry/offer") {
		return roles.ErrConflict
	}
	for k, v := range m.original.Fields {
		if !entryField(k) || reissueTypes[k] == "" || !m.permitted(k) {
			continue
		}
		key := k
		// 整卡由开户行字段的同一用途承载。
		if k == "bank.number" {
			key = "bank.name"
		}
		m.admit(tx, k, v, entryUse(m.Doc, 0, key).Scope)
	}
	m.pairs()
	m.photos(tx)
	return nil
}

// pairs 证件种类与号码成组复制，整卡两栏必须指向同一个原件。
func (m *ReissueMaterials) pairs() {
	for _, pair := range [][2]string{{"identity.kind", "identity.number"}, {"bank.name", "bank.number"}} {
		x, y := m.Values[pair[0]], m.Values[pair[1]]
		if x.Ref == 0 || y.Ref == 0 || pair[0] == "bank.name" && x.Ref != y.Ref {
			delete(m.Values, pair[0])
			delete(m.Values, pair[1])
		}
	}
}

// permitted 检查当前办理用途和新单本人范围，缺一方授权均不复制。
func (m *ReissueMaterials) permitted(k string) bool {
	return m.Matrix.Allows("handle", k, false) && m.Matrix.Allows("selfView", k, false)
}

// admit 锁定的密文类型、原单字段和使用事项一致才准许。
func (m *ReissueMaterials) admit(tx *ent.Tx, k string, v FormValue, scope string) bool {
	row, u := m.secrets[v.Ref], m.uses[v.Ref]
	if row == nil || u == nil || v.Edition <= 0 {
		return false
	}
	if m.profiles[v.Ref] != 0 {
		if v.Source != "SHARED" || row.Item != reissueTypes[k] && (k != "identity.kind" || row.Item != "ID") {
			return false
		}
	} else if row.Item != reissueTypes[k] || u.ScopeKey != scope {
		return false
	}
	m.Values[k], m.Until[k] = v, untilReissue(tx, u)
	return true
}

// untilReissue 无截止的用途只用于本次判断，不把远期时间写回数据库。
func untilReissue(tx *ent.Tx, u *ent.HcmPerRetention) time.Time {
	targetGuard(tx, u)
	end := time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
	for _, bound := range []*time.Time{u.UseUntil, u.DueAt} {
		if bound != nil && bound.Before(end) {
			end = *bound
		}
	}
	return end
}

// photos 双面任一件缺失就回填写，不能把单面改称双面。
func (m *ReissueMaterials) photos(tx *ent.Tx) {
	if m.original.Originals.Valid("APPROVAL") {
		m.photo(tx, "identity.photo", m.original.Originals.Files)
	}
	if m.original.Card.Category == "BANK_CARD" {
		m.photo(tx, "bank.photo", []per.Original{m.original.Card})
	}
}

// photo 必须为同一版原件，旧版核验不在复制清单中。
func (m *ReissueMaterials) photo(tx *ent.Tx, key string, files []per.Original) {
	v := m.original.Fields[key]
	if !m.permitted(key) || v.Ref <= 0 || v.Edition <= 0 {
		return
	}
	found := false
	var end time.Time
	for _, f := range files {
		if !m.boundFile(key, f) {
			return
		}
		found = found || f.ID == v.Ref
		// 一个资料项的截止取各件最早的时刻。
		if at := untilReissue(tx, m.uses[f.Secret]); end.IsZero() || at.Before(end) {
			end = at
		}
	}
	if found {
		m.Values[key], m.Until[key] = v, end
	}
}

// boundFile 原件、密文和本单对应类别的用途必须逐一吻合。
func (m *ReissueMaterials) boundFile(key string, f per.Original) bool {
	row, u, a := m.secrets[f.Secret], m.uses[f.Secret], m.assets[f.ID]
	if row == nil || row.UID != f.UID || row.Item != "ASSET" || u == nil || u.ScopeKey != f.Scope || a == nil || a.SecretID != f.Secret || a.Category != f.Category || a.Edition != f.Edition {
		return false
	}
	return f.Scope == entryUse(m.Doc, 0, fmt.Sprintf("%s/%s/%d", key, f.Category, a.Seq)).Scope
}

// Writable 新单不继承旧补交范围，现值保持只读。
func (m *ReissueMaterials) Writable(shared bool) []string {
	keys := slices.Sorted(maps.Keys(reissueTypes))
	keys = append(keys, "identity.photo", "bank.photo")
	var allowed []string
	if json.Unmarshal(m.Doc.AllowedFields, &allowed) != nil {
		return nil
	}
	return slices.DeleteFunc(keys, func(k string) bool {
		return k == "offer" || (k == "registration" || k == "materials") && !slices.Contains(allowed, k) || shared && sharedField(k) || !m.Matrix.Allows("selfView", k, true)
	})
}
