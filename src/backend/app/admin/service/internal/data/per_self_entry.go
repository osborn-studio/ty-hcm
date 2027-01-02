// 本人入口只按已核会话读取当前原单，返回投影所需的最小事实。
package data

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	arrival "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	review "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// SelfEntry 本人入口在锁内读取的当前单据、关联和允许项。
type SelfEntry struct {
	Form   EntryForm              // 当前填写稿与允许修改项
	Row    *ent.HcmPerDocket      // 当前修订的唯一单据
	Access *ent.HcmPerEntryAccess // 本次专用链接
}

// LoadSelfEntry 只认专用链接的当前版本，取消单仍可回报状态。
func LoadSelfEntry(ctx context.Context, tx *ent.Tx, k identity.EntryScope, at time.Time) (SelfEntry, error) {
	if tx == nil || at.IsZero() || !selfScopeReady(k) {
		return SelfEntry{}, roles.ErrForbidden
	}
	access, err := lockSelfAccess(ctx, tx, k, at)
	if err != nil {
		return SelfEntry{}, err
	}
	row, err := currentDocket(ctx, tx, access)
	if err != nil {
		return SelfEntry{}, err
	}
	// 取消后不再装载填写稿，只保留本人可见的最终状态。
	if row.Stage == "CANCELLED" || access.State == "CANCELLED" || access.State == "INVALID" {
		return SelfEntry{Form: EntryForm{Target: formTarget(row), Stage: row.Stage, Mode: row.FillMode}, Row: row, Access: access}, nil
	}
	form, err := LoadEntryForm(ctx, tx, k, at)
	if err != nil {
		return SelfEntry{}, err
	}
	return (SelfEntry{Form: form, Row: row, Access: access}).currentForm(ctx, tx)
}

// currentForm 共用资料重认可能已在同一锁内升版，重读后再交给本人。
func (e SelfEntry) currentForm(ctx context.Context, tx *ent.Tx) (SelfEntry, error) {
	if e.Form.Target.Version != e.Row.Version {
		row, err := tx.HcmPerDocket.Get(ctx, e.Row.ID)
		if err != nil {
			return SelfEntry{}, err
		}
		e.Row = row
	}
	return e, nil
}

// selfScopeReady 专用会话必须带齐入口、版本、绑定、代次和单据。
func selfScopeReady(k identity.EntryScope) bool {
	return k.Access > 0 && k.Version > 0 && k.Binding > 0 && k.Epoch > 0 && k.Case > 0
}

// errEntryMoved 登录核验以后、取锁以前，入口已被取消或换版。读取可以重新取一次，写入提示本人重新核对。
var errEntryMoved = errors.Join(roles.ErrWorkSetChanged, roles.ErrConflict)

// lockSelfAccess 锁内按专用链接、账号、成员、绑定和代次定位本人入口。
func lockSelfAccess(ctx context.Context, tx *ent.Tx, k identity.EntryScope, at time.Time) (*ent.HcmPerEntryAccess, error) {
	row, err := tx.HcmPerEntryAccess.Query().Where(e.ID(k.Access), e.Version(k.Version), e.BindingID(k.Binding), e.Epoch(k.Epoch),
		e.TenantID(int64(k.Tenant)), e.BookID(k.Book), e.CaseID(k.Case), e.UserID(int64(k.User)), e.MemberID(int64(k.Member)),
		e.Or(e.ExpiresAtIsNil(), e.ExpiresAtGT(at))).ForUpdate().Only(ctx)
	return row, entryMoved(err)
}

// entryMoved 锁内按核过的版本找不到，说明已被别人改过，不能报成服务故障。其他数据库错误原样交出，仍按服务不可用处理。
func entryMoved(err error) error {
	if ent.IsNotFound(err) {
		return errEntryMoved
	}
	return err
}

// Actor 只由专用链接的已核成员、账套和代次构造。
func (e SelfEntry) Actor() roles.Actor {
	return roles.Actor{TenantID: uint32(e.Row.TenantID), BookID: e.Row.BookID, UserID: uint32(e.Access.UserID),
		MembershipID: uint32(e.Access.MemberID), Epoch: e.Access.Epoch}
}

// Writer 本人填写人键与入口生成时一致。
func (e SelfEntry) Writer() string {
	return entryWriter(e.Access)
}

// Subject 当前办理的自然人键只取单据。
func (e SelfEntry) Subject() string { return e.Row.SubjectKey }

// binding 专用链接的绑定位始终存在。
func (e SelfEntry) binding() int64 {
	if e.Access.BindingID == nil {
		return 0
	}
	return *e.Access.BindingID
}

// selfBit 本人字段与补交项共用同一份位定义。
func selfBit(key string) perstore.ProfileItems {
	switch key {
	case "name":
		return perstore.NameValue
	case "phone":
		return perstore.PhoneValue
	// 证件和卡片各共用一个资料位。
	case "identity.kind", "identity.number":
		return perstore.IDValue
	case "bank.name", "bank.number":
		return perstore.CardValue
	case "identity.photo":
		return perstore.IDPhoto
	case "bank.photo":
		return perstore.CardPhoto
	}
	return 0
}

// IndependentPlan 新人尚无正式档案，代录与本人按同一份原单提取应补项。
func (f EntryForm) IndependentPlan() perstore.EntryPlan {
	plan := perstore.EntryPlan{Stage: f.Stage}
	if f.Stage == "FILL" || f.Stage == "SUPPLEMENT" {
		plan.Collect = returns(f.Content.Returns)
	}
	return plan
}

// returns 只把仍需本人改动的补交项计为待补。
func returns(items map[string]FormReturn) perstore.ProfileItems {
	var out perstore.ProfileItems
	for key, item := range items {
		if item.ReadOnly {
			continue
		}
		out |= selfBit(key)
	}
	return out
}

// selfItem 本人字段对应的密文用途。
func selfItem(key string) string {
	switch key {
	case "name":
		return "NAME"
	case "phone":
		return "PHONE"
	case "identity.kind":
		return "PROFILE"
	case "identity.number":
		return "ID"
	case "bank.name", "bank.number":
		return "CARD"
	}
	return ""
}

// Values 本人可见的现值：本单自有字段统一走共用解封口，共用资料只读当前在用版本。
func (e SelfEntry) Values(ctx context.Context, tx *ent.Tx, store SecretRepo) (map[string]string, error) {
	own, shared := selfValueGroups(e.Form)
	r := &selfValueRead{entry: e, ctx: ctx, tx: tx, store: store, out: map[string]string{}}
	if err := r.own(own); err != nil {
		return nil, err
	}
	// 共用值按本单引用的现值版次核对，版本不一致不返回旧值。
	if err := r.shared(shared); err != nil {
		return nil, err
	}
	r.photoFlags()
	return r.out, nil
}

// selfValueGroups 按字段来源拆分本单自有值与共用值。
func selfValueGroups(form EntryForm) ([]string, []string) {
	var own, shared []string
	for _, key := range []string{"name", "phone", "identity.kind", "identity.number", "bank.name", "bank.number"} {
		v := form.Content.Fields[key]
		if v.Ref <= 0 || v.Edition <= 0 || selfItem(key) == "" {
			continue
		}
		if v.Source == "SHARED" {
			shared = append(shared, key)
		} else {
			own = append(own, key)
		}
	}
	return own, shared
}

// selfValueRead 在一次锁内事务聚合本人可见现值。
type selfValueRead struct {
	entry SelfEntry
	ctx   context.Context
	tx    *ent.Tx
	store SecretRepo
	out   map[string]string
}

// own 本单自有字段只通过共用解封口读取，未获权或跨版同样整批拒绝。
func (r *selfValueRead) own(keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	vals, err := (EntryUnseal{Store: r.store}).Read(r.ctx, r.tx, EntryUnsealQuery{Docket: r.entry.Row, Form: r.entry.Form, Fields: keys, Allowed: keys})
	if err != nil {
		return err
	}
	for key, value := range vals {
		r.out[key] = value
	}
	return nil
}

// shared 共用值只读取与当前档案现值版本一致的字段。
func (r *selfValueRead) shared(keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	if r.entry.Form.Content.Retake && !r.entry.Form.shared {
		return r.priorValues(keys)
	}
	rows, err := r.entry.sharedRows(r.ctx, r.tx)
	if err != nil {
		return err
	}
	read := selfSharedRead{entry: r.entry, ctx: r.ctx, tx: r.tx, store: r.store, rows: rows}
	return r.readShared(keys, read)
}

// readShared 只将当前原单仍可使用的现值加入本人回读。
func (r *selfValueRead) readShared(keys []string, read selfSharedRead) error {
	// 逐项读取与当前档案现值一致的共用字段。
	for _, key := range keys {
		text, err := read.text(key)
		if err != nil {
			return err
		}
		if text != "" {
			r.out[key] = text
		}
	}
	return nil
}

// photoFlags 照片只回报是否已有可用原件，不暴露编号。
func (r *selfValueRead) photoFlags() {
	if r.entry.Form.Content.Fields["identity.photo"].Ref > 0 && r.entry.hasOriginal() {
		r.out["identity.photo"] = "1"
	}
	if r.entry.Form.Content.Fields["bank.photo"].Ref > 0 && r.entry.Form.Content.Card.ID > 0 {
		r.out["bank.photo"] = "1"
	}
}

// hasOriginal 已归单证件至少一份且属于本修订。
func (e SelfEntry) hasOriginal() bool {
	for _, file := range e.Form.Content.Originals.Files {
		if file.ID > 0 {
			return true
		}
	}
	return false
}

// sharedRows 先取本人当前有效共用资料，字段版次不一致时不返回旧值。
func (e SelfEntry) sharedRows(ctx context.Context, tx *ent.Tx) (map[string]*ent.HcmPerProfile, error) {
	rows := map[string]*ent.HcmPerProfile{}
	if e.Row.PersonID == nil {
		return rows, nil
	}
	found, err := (ProfileWorkQuery{Tenant: e.Row.TenantID, Person: *e.Row.PersonID, At: e.Form.profileAt}).currentProfiles(ctx, tx)
	if err != nil {
		return nil, err
	}
	// 同一档案项对应的字段共用一份现值版本。
	for _, row := range found {
		for _, key := range sharedKeys(row.FieldCode) {
			rows[key] = row
		}
	}
	return rows, nil
}

// selfSharedRead 在一次锁内事务读取共用资料现值与证件类别。
type selfSharedRead struct {
	entry SelfEntry
	ctx   context.Context
	tx    *ent.Tx
	store SecretRepo
	rows  map[string]*ent.HcmPerProfile
}

// text 共用字段必须先与本单现值版本一致，再按用途解锁。
func (r selfSharedRead) text(key string) (string, error) {
	v := r.entry.Form.Content.Fields[key]
	row := r.rows[key]
	if !sharedValueMatches(v, row) {
		return "", nil
	}
	if r.store.Keys == nil {
		return "", roles.ErrForbidden
	}
	secret, used, err := r.secret(key, v, row)
	// 用途失效、缺字段或跨版都不能返回旧值。
	if err != nil || !usable(used) {
		if err == nil {
			err = roles.ErrNotFound
		}
		return "", err
	}
	if key == "identity.kind" {
		return r.kind(secret)
	}
	return r.value(key, secret)
}

// value 验读共用密文并按银行卡结构取出所需项。
func (r selfSharedRead) value(key string, secret *ent.HcmPerSecret) (string, error) {
	raw, err := r.store.Keys.verify(secret)
	if err != nil {
		return "", errSecret
	}
	return entrySecretValue(key, raw)
}

// sharedValueMatches 共用引用、资料版号与来源必须同时与现值一致。
func sharedValueMatches(v FormValue, row *ent.HcmPerProfile) bool {
	return row != nil && row.SecretID != nil && row.Edition > 0 && *row.SecretID == v.Ref && row.Edition == v.Edition
}

// secret 共用密文类别以档案项为准，身份证种类和号码共用同一份证件密文。
func (r selfSharedRead) secret(key string, v FormValue, row *ent.HcmPerProfile) (*ent.HcmPerSecret, *ent.HcmPerRetention, error) {
	item := row.FieldCode
	if item != "ID" && item != "NAME" && item != "PHONE" && item != "CARD" {
		item = selfItem(key)
	}
	secret, err := r.tx.HcmPerSecret.Query().Where(s.ID(v.Ref), s.TenantID(r.entry.Row.TenantID), s.Item(item),
		s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).ForShare().Only(r.ctx)
	if err != nil {
		return nil, nil, err
	}
	used, err := r.tx.HcmPerRetention.Query().Where(u.TenantID(r.entry.Row.TenantID), u.SecretID(v.Ref), u.ProfileID(row.ID),
		u.State("OPEN"), u.ClosedAtIsNil(), u.Or(u.UseUntilIsNil(), u.UseUntilGT(r.entry.Form.profileAt))).Order(ent.Desc(u.FieldID)).First(r.ctx)
	return secret, used, err
}

// kind 证件种类只取本人已核准的证件登记，不从号码或页面推断。
func (r selfSharedRead) kind(secret *ent.HcmPerSecret) (string, error) {
	if secret.Marker == nil || r.entry.Row.PersonID == nil {
		return "", roles.ErrConflict
	}
	ident, err := r.tx.HcmPerIdentifier.Query().Where(i.TenantID(r.entry.Row.TenantID), i.PersonID(*r.entry.Row.PersonID), i.Kind("VERIFIED"),
		i.ValueKey(*secret.Marker), i.ReplacedByIsNil(), i.ValidUntilIsNil()).ForShare().Only(r.ctx)
	if err != nil {
		return "", err
	}
	return ident.Namespace, nil
}

// Reasons 只解封本修订核验记录引用过的说明。
func (e SelfEntry) Reasons(ctx context.Context, tx *ent.Tx, store SecretRepo) (map[int64]string, error) {
	ids := e.reasonIDs()
	if len(ids) == 0 {
		return map[int64]string{}, nil
	}
	if err := e.reasonCommands(ctx, tx, ids); err != nil {
		return nil, err
	}
	// 没有关联本版核验命令的引用不解封。
	for id, command := range ids {
		if command <= 0 {
			delete(ids, id)
		}
	}
	r := selfReasonRead{entry: e, ctx: ctx, tx: tx, store: store}
	return r.texts(ids)
}

// reasonIDs 只收集本单补交项实际引用过的原因编号。
func (e SelfEntry) reasonIDs() map[int64]int64 {
	ids := map[int64]int64{}
	for _, item := range e.Form.Content.Returns {
		for _, id := range append([]int64{item.Reason}, item.More...) {
			if id > 0 {
				ids[id] = 0
			}
		}
	}
	return ids
}

// reasonCommands 说明密文必须属于本修订产生该退回记录的同一命令。
func (e SelfEntry) reasonCommands(ctx context.Context, tx *ent.Tx, ids map[int64]int64) error {
	rows, err := tx.HcmPerReview.Query().Where(review.TenantID(e.Row.TenantID), review.BookID(e.Row.BookID),
		review.RevisionID(e.Row.RevisionID), review.ReasonRefIn(keysOf(ids)...)).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if row.ReasonRef != nil {
			ids[*row.ReasonRef] = row.CommandID
		}
	}
	return nil
}

// selfReasonRead 在一组已锁命令内解封本人补交原因。
type selfReasonRead struct {
	entry SelfEntry
	ctx   context.Context
	tx    *ent.Tx
	store SecretRepo
}

// texts 按原单批量核对命令和保留用途，再按编号解封。
func (r selfReasonRead) texts(ids map[int64]int64) (map[int64]string, error) {
	out := map[int64]string{}
	if r.store.Keys == nil || len(ids) == 0 {
		return out, nil
	}
	rows, err := r.tx.HcmPerSecret.Query().Where(s.IDIn(keysOf(ids)...), s.TenantID(r.entry.Row.TenantID), s.Item("REASON"),
		s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).ForShare().All(r.ctx)
	if err != nil {
		return nil, err
	}
	// 逐项绑定本修订核验命令，不接受其他说明。
	if err = r.checkReasons(ids, rows); err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID], err = r.reasonText(row)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// checkReasons 每个说明只取最近一笔未关闭的保留用途。
func (r selfReasonRead) checkReasons(ids map[int64]int64, rows []*ent.HcmPerSecret) error {
	uses, err := r.tx.HcmPerRetention.Query().Where(u.TenantID(r.entry.Row.TenantID), u.SecretIDIn(keysOf(ids)...), u.State("OPEN"), u.ClosedAtIsNil()).Order(ent.Asc(u.FieldID)).All(r.ctx)
	if err != nil {
		return err
	}
	live := map[int64]bool{}
	for _, use := range uses {
		live[use.SecretID] = usable(use)
	}
	// 未关联实际核验命令的引用不解封。
	for _, row := range rows {
		if !live[row.ID] || row.CommandID == nil || *row.CommandID != ids[row.ID] {
			return roles.ErrNotFound
		}
		delete(ids, row.ID)
	}
	for _, command := range ids {
		if command > 0 {
			return roles.ErrNotFound
		}
	}
	return nil
}

// reasonText 逐项说明按密封时的结构解包，兼容早期文本。
func (r selfReasonRead) reasonText(row *ent.HcmPerSecret) (string, error) {
	raw, err := r.store.Keys.verify(row)
	if err != nil {
		return "", errSecret
	}
	defer clear(raw)
	var note struct {
		Reason string `json:"reason"` // 退回的说明正文
	}
	if json.Unmarshal(raw, &note) == nil {
		return note.Reason, nil
	}
	return string(raw), nil
}

// keysOf 说明引用按稳定顺序查询。
func keysOf(ids map[int64]int64) []int64 {
	out := make([]int64, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	return out
}

// Offer 只解封本单为本人保留的安排用途。
func (e SelfEntry) Offer(ctx context.Context, tx *ent.Tx, store SecretRepo) (per.EntryArrangement, error) {
	ref, err := e.offerRef()
	if err != nil || store.Keys == nil {
		return per.EntryArrangement{}, roles.ErrNotFound
	}
	row, err := e.offerSecret(ctx, tx, ref)
	if err != nil {
		return per.EntryArrangement{}, err
	}
	if err = e.offerUse(ctx, tx, ref); err != nil {
		return per.EntryArrangement{}, err
	}
	// 验读密文后只投影本人可读安排。
	raw, err := store.Keys.verify(row)
	if err != nil {
		return per.EntryArrangement{}, errSecret
	}
	defer clear(raw)
	return projectOffer(raw)
}

// offerRef 只读取原单保存的密封安排编号。
func (e SelfEntry) offerRef() (int64, error) {
	var refs struct {
		Offer int64 `json:"offer,string"`
	}
	if json.Unmarshal(e.Row.Form, &refs) != nil || refs.Offer <= 0 {
		return 0, roles.ErrNotFound
	}
	return refs.Offer, nil
}

// offerSecret 安排密文必须归本单本修订且未清除。
func (e SelfEntry) offerSecret(ctx context.Context, tx *ent.Tx, ref int64) (*ent.HcmPerSecret, error) {
	return tx.HcmPerSecret.Query().Where(s.ID(ref), s.TenantID(e.Row.TenantID), s.CaseID(e.Row.CaseID), s.Item("OFFER"),
		s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).ForShare().Only(ctx)
}

// offerUse 安排用途必须仍属本单本人和公司且在保留期内。
func (e SelfEntry) offerUse(ctx context.Context, tx *ent.Tx, ref int64) error {
	used, err := tx.HcmPerRetention.Query().Where(u.TenantID(e.Row.TenantID), u.BookID(e.Row.BookID), u.CaseID(e.Row.CaseID),
		u.SubjectKey(e.Row.SubjectKey), u.CompanyKey(e.Row.CompanyKey), u.SecretID(ref), u.State("OPEN"), u.ClosedAtIsNil()).First(ctx)
	if err != nil {
		return err
	}
	if !usable(used) {
		return roles.ErrNotFound
	}
	return nil
}

// ArrivalFact 只有本修订已核实的报到事实才计为已报到。
func (e SelfEntry) ArrivalFact(ctx context.Context, tx *ent.Tx) (string, error) {
	seen, err := tx.HcmPerArrival.Query().Where(arrival.TenantID(e.Row.TenantID), arrival.BookID(e.Row.BookID),
		arrival.CaseID(e.Row.CaseID), arrival.RevisionID(e.Row.RevisionID), arrival.Kind("REPORT")).Exist(ctx)
	if err != nil || !seen {
		return "", err
	}
	return "REPORT", nil
}

// Plan 本人当前步骤只按档案差异和本单待补项计算，在审时同样复核共用资料是否变化。
func (e SelfEntry) Plan(ctx context.Context, tx *ent.Tx, store SecretRepo) (perstore.EntryPlan, error) {
	if e.Row.PersonID == nil {
		return e.Form.IndependentPlan(), nil
	}
	k := EntryProfileCheck{Operator: EntryOperator{Actor: e.Actor(), Binding: e.binding(), Person: e.Row.SubjectKey,
		At: e.Form.profileAt}, Revision: e.Row.RevisionID, Root: *e.Row.PersonID,
		Materials: EntryProfileMaterials{Store: store}.Read}
	return k.LockedPlan(ctx, tx)
}

// enforcePlan 本人保存前按锁内差异复核步骤，未送审时只作废相关核验。
func (e SelfEntry) enforcePlan(ctx context.Context, tx *ent.Tx, store SecretRepo) error {
	plan, err := e.Plan(ctx, tx, store)
	if err != nil {
		return err
	}
	if plan.Stage != e.Form.Stage {
		return roles.ErrConflict
	}
	if plan.Invalidate == 0 || e.Row.PersonID == nil {
		return nil
	}
	// 只把本次计划判定受影响的项置失效，未涉及的核验继续有效。
	values := map[string]int64{}
	for _, key := range planKeys(plan.Invalidate) {
		values[key] = 0
	}
	scope := entryReviewScope{tenant: e.Row.TenantID, book: e.Row.BookID, revision: e.Row.RevisionID}
	return scope.invalidateItems(ctx, tx, values, &e.Form.Content)
}

// planKeys 将差异位映射到原核验项，联动范围由同一 EntryRecheck 展开。
func planKeys(items perstore.ProfileItems) []string {
	order := []struct {
		bit perstore.ProfileItems
		key string
	}{
		{perstore.NameValue, "name"}, {perstore.PhoneValue, "phone"}, {perstore.IDValue, "identity.number"},
		{perstore.CardValue, "bank.number"}, {perstore.IDPhoto, "identity.photo"}, {perstore.CardPhoto, "bank.photo"},
	}
	var keys []string
	// 按固定顺序输出已命中的原核验项。
	for _, item := range order {
		if items&item.bit != 0 {
			keys = append(keys, item.key)
		}
	}
	return keys
}

// SelfPhotos 本人已归单的原件定位，不含密文编号。
type SelfPhotos struct {
	Front int64 // 人像面
	Back  int64 // 国徽面
	Both  bool  // 已勾双面同件
	Page  int64 // 其他证件页
	Card  int64 // 工资卡
}

// Photos 归单原件必须仍属本修订且未被换版。
func (e SelfEntry) Photos(ctx context.Context, tx *ent.Tx) (SelfPhotos, error) {
	out, ids := e.photoSlots()
	for id, secret := range ids {
		if err := e.picture(ctx, tx, id, secret); err != nil {
			return SelfPhotos{}, err
		}
	}
	return out, nil
}

// photoSlots 收集本单当前原件定位，原图与银行卡分别记录。
func (e SelfEntry) photoSlots() (SelfPhotos, map[int64]int64) {
	var out SelfPhotos
	ids := map[int64]int64{}
	for _, file := range e.Form.Content.Originals.Files {
		// 按槽位记录证件正反面和其他资料页。
		setPhotoSlot(&out, file.Category, file.ID)
		if file.ID > 0 {
			ids[file.ID] = file.Secret
		}
	}
	// 双面同件与工资卡各保留自己的原件定位。
	out.Both = e.Form.Content.Originals.Confirmed
	if e.Form.Content.Card.ID > 0 {
		out.Card = e.Form.Content.Card.ID
		ids[out.Card] = e.Form.Content.Card.Secret
	}
	return out, ids
}

// setPhotoSlot 把原件类别映射到本人可见槽位。
func setPhotoSlot(out *SelfPhotos, category string, id int64) {
	switch category {
	case "ID_FRONT", "ID_BOTH":
		out.Front = id
	case "ID_BACK":
		out.Back = id
	case "ID_INFO":
		out.Page = id
	}
}

// picture 原件、密文和保留用途须同时属于本单当前版本。
func (e SelfEntry) picture(ctx context.Context, tx *ent.Tx, id, secret int64) error {
	if err := e.assetLive(ctx, tx, id, secret); err != nil {
		return err
	}
	if err := e.secretLive(ctx, tx, secret); err != nil {
		return err
	}
	// 保留用途仍须有效。
	used, err := tx.HcmPerRetention.Query().Where(u.TenantID(e.Row.TenantID), u.SecretID(secret), u.State("OPEN"),
		u.ClosedAtIsNil()).Order(ent.Desc(u.FieldID)).First(ctx)
	if err != nil {
		return err
	}
	if !usable(used) {
		return roles.ErrNotFound
	}
	return nil
}

// assetLive 原件必须仍有效且对应密文编号非空。
func (e SelfEntry) assetLive(ctx context.Context, tx *ent.Tx, id, secret int64) error {
	ok, err := tx.HcmPerAsset.Query().Where(a.ID(id), a.TenantID(e.Row.TenantID), a.SupersededAtIsNil()).Exist(ctx)
	if err != nil {
		return err
	}
	if !ok || secret <= 0 {
		return roles.ErrConflict
	}
	return nil
}

// secretLive 原件密文必须归本单且尚未清除。
func (e SelfEntry) secretLive(ctx context.Context, tx *ent.Tx, secret int64) error {
	ok, err := tx.HcmPerSecret.Query().Where(s.ID(secret), s.TenantID(e.Row.TenantID), s.CaseID(e.Row.CaseID), s.CipherNotNil(),
		s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil()).Exist(ctx)
	if err != nil || !ok {
		return roles.ErrNotFound
	}
	return nil
}

// SelfWriteContext 一次本人写入共用的事务、密钥与受理命令。
type SelfWriteContext struct {
	TX      *ent.Tx
	Store   SecretRepo
	Command int64
}

// SaveValues 只密封本次掩码内的改动项，原单版本由同一事务复核。
func (e SelfEntry) SaveValues(ctx context.Context, w SelfWriteContext, values map[string]string) error {
	if e.Form.shared || e.Form.NeedsRetake() {
		// 已转正式档案的单据不再接收普通值改写，只能补交原件。
		return roles.ErrForbidden
	}
	if err := e.enforcePlan(ctx, w.TX, w.Store); err != nil {
		return err
	}
	w.Store.Session = e.Actor()
	m := EntryMaterials{Store: w.Store, Command: w.Command,
		Write: SelfWrite{Session: e.Scope(), Target: e.Form.Target, At: time.Now().UTC(), Store: w.Store}}
	return m.Save(ctx, w.TX, values)
}

// Scope 重新构造专用会话凭据，不能从页面取用户或成员。
func (e SelfEntry) Scope() identity.EntryScope {
	return identity.EntryScope{Tenant: uint32(e.Row.TenantID), Book: e.Row.BookID, User: uint32(e.Access.UserID),
		Member: uint32(e.Access.MemberID), Binding: e.binding(), Epoch: e.Access.Epoch, Case: e.Row.CaseID,
		Access: e.Access.ID, Version: e.Access.Version}
}

// Declare 落本人真实性证据并切步，证据与原单版本同一事务。
func (e SelfEntry) Declare(ctx context.Context, w SelfWriteContext, confirm map[string]int64, values map[string]string) error {
	session := e.Scope()
	if session.Binding <= 0 || session.User == 0 || session.Member == 0 {
		return roles.ErrForbidden
	}
	if err := e.enforcePlan(ctx, w.TX, w.Store); err != nil {
		return err
	}
	// 工作截止需先把已确认的资料转为本单合法副本。
	if e.Form.Content.Retake && e.Form.Content.independentValues() != nil {
		if len(values) > 0 {
			return roles.ErrConflict
		}
		return e.confirmedCopy(ctx, w, confirm)
	}
	if len(values) > 0 {
		return e.declareChanges(ctx, w, confirm, values)
	}
	return e.declareSaved(ctx, w, confirm)
}

// declareSaved 未随本次签署改值时沿用原单当前依据。
func (e SelfEntry) declareSaved(ctx context.Context, w SelfWriteContext, confirm map[string]int64) error {
	session := e.Scope()
	proof, err := e.truthProof(ctx, w, session, e.Row.BasisDigest)
	if err != nil {
		return err
	}
	// 声明证据与切步一起提交，重试沿用同一条命令。
	return SaveEntryForm(ctx, w.TX, SelfWrite{Session: session, Target: e.Form.Target, Store: w.Store, At: time.Now().UTC(),
		Digest: e.Row.BasisDigest, Confirm: confirm, Submit: true, Truth: proof, Command: w.Command})
}

// truthProof 写入本人真实性证据并返回其编号。
func (e SelfEntry) truthProof(ctx context.Context, w SelfWriteContext, session identity.EntryScope, digest string) (int64, error) {
	row, err := w.TX.HcmPerEvidence.Create().SetTenantID(e.Row.TenantID).SetBookID(e.Row.BookID).SetRevisionID(e.Row.RevisionID).
		SetCommandID(w.Command).SetMemberID(int64(session.Member)).SetBindingID(session.Binding).SetActorKey(e.Row.SubjectKey).
		SetEventKey("ENTRY_TRUTH").SetEdition(e.Row.Version).SetBasis([]byte(`{"truth":true}`)).SetDigest(digest).Save(ctx)
	if err != nil {
		return 0, err
	}
	return row.ID, nil
}

// ProxyAnswer 本人对代录内容的当前结论只取本修订最新证据。
func (e SelfEntry) ProxyAnswer(ctx context.Context, tx *ent.Tx) (string, error) {
	if !perstore.EntryConfirmationAllowed(ctx, tx, e.Row) {
		v, err := SharedDispute(ctx, tx, e.Row)
		return v.State, err
	}
	record, err := perstore.ProxyStatus(ctx, tx, e.Row)
	if err != nil {
		// 无证据或资料已改版都表示本次确认不再有效，由本人重新核对。
		if errors.Is(err, flow.ErrConflict) {
			return "", nil
		}
		return "", err
	}
	switch record.Response {
	case "DISPUTED", "REOPEN":
		return "CHECK", nil
	case "UPHELD", "CORRECTED":
		return "ACCEPT", nil
	}
	return "", nil
}

// ProxyRecord 本修订最新代录结论，无当前记录或资料已改版时返回冲突。
func (e SelfEntry) ProxyRecord(ctx context.Context, tx *ent.Tx) (per.ProxyRecord, error) {
	return perstore.ProxyStatus(ctx, tx, e.Row)
}

// NextEdition 服务端计算下一版原件，不接受页面指定版本。
func (e SelfEntry) NextEdition(category string, sequence int32) int64 {
	c := e.Form.Content
	// 登记表、其他材料和工资卡独立计版。
	if materialUpload(category) {
		return c.previous(UploadPlan{Category: category, Sequence: sequence}).Edition + 1
	}
	if category == "BANK_CARD" {
		return c.Card.Edition + 1
	}
	// 其他证件按页面顺序逐页递增。
	if c.Originals.Other {
		if sequence > 0 && int(sequence) <= len(c.Originals.Files) {
			return c.Originals.Files[sequence-1].Edition + 1
		}
		return 1
	}
	// 居民身份证按同槽位替换时递增版号。
	for _, file := range c.Originals.Files {
		if file.Category == category {
			return file.Edition + 1
		}
	}
	return 1
}

// SelfAnswerWrite 本人确认或报错所需的事务、密钥与受理输入。
type SelfAnswerWrite struct {
	TX      *ent.Tx
	Store   SecretRepo
	Command int64
	Action  string
	Reason  string
	Checked []string
}

// SaveAnswer 本人确认或报错，说明密封后只以引用进入证据。
func (e SelfEntry) SaveAnswer(ctx context.Context, w SelfAnswerWrite) error {
	ref, err := w.reasonRef(ctx, e)
	if err != nil {
		return err
	}
	if !perstore.EntryConfirmationAllowed(ctx, w.TX, e.Row) {
		return e.sharedAnswer(ctx, w, ref)
	}
	cmd, err := w.TX.HcmCommand.Get(ctx, w.Command)
	if err != nil {
		return err
	}
	event := perstore.ProxyEvent{Command: cmd, Action: per.ProxyAction{Kind: w.Action, ReasonRef: ref, Checked: w.Checked},
		Actor: flow.Actor{MemberID: uint32(e.Access.MemberID), BindingID: e.binding(), PersonKey: e.Row.SubjectKey}}
	// 记录提出异议的字段版本，后续暂存不得挪动更正起点。
	if w.Action == "DISPUTE" {
		event.Reported = map[string]int64{}
		for key, value := range e.Form.Content.Fields {
			event.Reported[key] = value.ChangedEdition()
		}
	}
	return event.Append(ctx, w.TX, e.Row)
}

// reasonRef 报错说明沿用统一代录用途前缀，确认不额外写密文。
func (w SelfAnswerWrite) reasonRef(ctx context.Context, e SelfEntry) (int64, error) {
	if w.Action != "DISPUTE" {
		return 0, nil
	}
	used := entryUse(e.Row, w.Command, "proxy.dispute")
	// 代录说明沿用统一用途前缀，便于原经办与核实人按同一口径读取。
	used.Scope = "entry/proxy"
	w.Store.Session = e.Actor()
	sealed, err := w.Store.Write(ctx, w.TX, SecretWrite{Use: used, Item: "REASON", Plain: []byte(w.Reason)})
	if err != nil {
		return 0, err
	}
	return sealed.ID, nil
}

// declareChanges 只持久化一次，改值、逐项失效、真实性声明和送交共用最终依据。
func (e SelfEntry) declareChanges(ctx context.Context, w SelfWriteContext, confirm map[string]int64, values map[string]string) error {
	if e.Form.shared {
		return roles.ErrForbidden
	}
	w.Store.Session = e.Actor()
	m := EntryMaterials{Store: w.Store, Command: w.Command, Write: SelfWrite{Session: e.Scope(), Target: e.Form.Target, Store: w.Store, Submit: true, Confirm: confirm, Values: map[string]int64{}}}
	f, err := m.load(ctx, w.TX)
	if err != nil {
		return err
	}
	// 仅使用本人本步可改字段，证件与卡仍按整组规则密封。
	if err = m.sealValues(ctx, w.TX, f, values); err != nil {
		return err
	}
	return e.signChanges(ctx, w, m, f)
}

// signChanges 将最终改值版本与本人签署绑定。
func (e SelfEntry) signChanges(ctx context.Context, w SelfWriteContext, m EntryMaterials, f *materialForm) error {
	next, err := m.updated(f)
	if err != nil {
		return err
	}
	next.Truth, err = e.truthProof(ctx, w, next.Session, next.Digest)
	if err != nil {
		return err
	}
	return next.saveForm(ctx, w.TX, f.EntryForm)
}
