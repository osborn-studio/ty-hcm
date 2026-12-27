// 本人入口只按已核会话读取当前原单，返回投影所需的最小事实。
package data

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	arrival "go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	i "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	review "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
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
	if tx == nil || at.IsZero() || k.Access <= 0 || k.Version <= 0 || k.Binding <= 0 || k.Epoch <= 0 || k.Case <= 0 {
		return SelfEntry{}, roles.ErrForbidden
	}
	access, err := tx.HcmPerEntryAccess.Query().Where(e.ID(k.Access), e.Version(k.Version), e.BindingID(k.Binding), e.Epoch(k.Epoch),
		e.TenantID(int64(k.Tenant)), e.BookID(k.Book), e.CaseID(k.Case), e.UserID(int64(k.User)), e.MemberID(int64(k.Member)),
		e.Or(e.ExpiresAtIsNil(), e.ExpiresAtGT(at))).ForUpdate().Only(ctx)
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
	return SelfEntry{Form: form, Row: row, Access: access}, nil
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
	out := map[string]string{}
	var own, shared []string
	for _, key := range []string{"name", "phone", "identity.kind", "identity.number", "bank.name", "bank.number"} {
		v := e.Form.Content.Fields[key]
		if v.Ref <= 0 || v.Edition <= 0 || selfItem(key) == "" {
			continue
		}
		if v.Source == "SHARED" {
			shared = append(shared, key)
		} else {
			own = append(own, key)
		}
	}
	// 本单自有字段只通过共用解封口读取，未获权或跨版同样整批拒绝。
	if len(own) > 0 {
		vals, err := (EntryUnseal{Store: store}).Read(ctx, tx, EntryUnsealQuery{Docket: e.Row, Form: e.Form, Fields: own, Allowed: own})
		if err != nil {
			return nil, err
		}
		for key, value := range vals {
			out[key] = value
		}
	}
	// 共用值按本单引用的现值版次核对，版本不一致不返回旧值。
	if len(shared) > 0 {
		rows, err := e.sharedRows(ctx, tx)
		if err != nil {
			return nil, err
		}
		for _, key := range shared {
			text, err := e.sharedText(ctx, tx, store, rows, key)
			if err != nil {
				return nil, err
			}
			if text != "" {
				out[key] = text
			}
		}
	}
	// 照片只回报是否已有可用原件，不暴露编号。
	if e.Form.Content.Fields["identity.photo"].Ref > 0 && e.hasOriginal() {
		out["identity.photo"] = "1"
	}
	if e.Form.Content.Fields["bank.photo"].Ref > 0 && e.Form.Content.Card.ID > 0 {
		out["bank.photo"] = "1"
	}
	return out, nil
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
	root := e.Row.PersonID
	if root == nil {
		return rows, nil
	}
	found, err := (ProfileWorkQuery{Tenant: e.Row.TenantID, Person: *root, At: time.Now().UTC()}).currentProfiles(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, row := range found {
		for _, key := range sharedKeys(row.FieldCode) {
			rows[key] = row
		}
	}
	return rows, nil
}

// sharedText 共用字段必须先与本单现值版本一致，再按用途解锁。
func (e SelfEntry) sharedText(ctx context.Context, tx *ent.Tx, store SecretRepo, rows map[string]*ent.HcmPerProfile, key string) (string, error) {
	v := e.Form.Content.Fields[key]
	row := rows[key]
	if row == nil || row.SecretID == nil || *row.SecretID != v.Ref || row.Edition != v.Edition {
		return "", nil
	}
	if store.Keys == nil {
		return "", roles.ErrForbidden
	}
	// 共用密文类别以档案项为准，身份证种类和号码共用同一份证件密文。
	item := row.FieldCode
	if item != "ID" && item != "NAME" && item != "PHONE" && item != "CARD" {
		item = selfItem(key)
	}
	secret, err := tx.HcmPerSecret.Query().Where(s.ID(v.Ref), s.TenantID(e.Row.TenantID), s.Item(item),
		s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).ForShare().Only(ctx)
	if err != nil {
		return "", err
	}
	used, err := tx.HcmPerRetention.Query().Where(u.TenantID(e.Row.TenantID), u.SecretID(v.Ref), u.ProfileID(row.ID),
		u.State("OPEN"), u.ClosedAtIsNil(), u.Or(u.UseUntilIsNil(), u.UseUntilGT(time.Now().UTC()))).Order(ent.Desc(u.FieldID)).First(ctx)
	if err != nil {
		return "", err
	}
	if !usable(used) {
		return "", roles.ErrNotFound
	}
	if key == "identity.kind" {
		// 证件种类只取本人已核准的证件登记，不从号码或页面推断。
		if secret.Marker == nil || e.Row.PersonID == nil {
			return "", roles.ErrConflict
		}
		ident, err := tx.HcmPerIdentifier.Query().Where(i.TenantID(e.Row.TenantID), i.PersonID(*e.Row.PersonID), i.Kind("VERIFIED"),
			i.ValueKey(*secret.Marker), i.ReplacedByIsNil(), i.ValidUntilIsNil()).ForShare().Only(ctx)
		if err != nil {
			return "", err
		}
		return ident.Namespace, nil
	}
	raw, err := store.Keys.verify(secret)
	if err != nil {
		return "", errSecret
	}
	return entrySecretValue(key, raw)
}

// Reasons 只解封本修订核验记录引用过的说明。
func (e SelfEntry) Reasons(ctx context.Context, tx *ent.Tx, store SecretRepo) (map[int64]string, error) {
	ids := map[int64]int64{}
	for _, item := range e.Form.Content.Returns {
		for _, id := range append([]int64{item.Reason}, item.More...) {
			if id > 0 {
				ids[id] = 0
			}
		}
	}
	if len(ids) == 0 {
		return map[int64]string{}, nil
	}
	rows, err := tx.HcmPerReview.Query().Where(review.TenantID(e.Row.TenantID), review.BookID(e.Row.BookID),
		review.RevisionID(e.Row.RevisionID), review.ReasonRefIn(keysOf(ids)...)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.ReasonRef != nil {
			ids[*row.ReasonRef] = row.CommandID
		}
	}
	out := map[int64]string{}
	for id, command := range ids {
		if command <= 0 || store.Keys == nil {
			continue
		}
		text, err := e.reason(ctx, tx, store, id, command)
		if err != nil {
			return nil, err
		}
		out[id] = text
	}
	return out, nil
}

// reason 说明密文必须属于产生该退回记录的同一命令。
func (e SelfEntry) reason(ctx context.Context, tx *ent.Tx, store SecretRepo, id, command int64) (string, error) {
	row, err := tx.HcmPerSecret.Query().Where(s.ID(id), s.TenantID(e.Row.TenantID), s.CommandID(command), s.Item("REASON"),
		s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).ForShare().Only(ctx)
	if err != nil {
		return "", err
	}
	used, err := tx.HcmPerRetention.Query().Where(u.TenantID(e.Row.TenantID), u.SecretID(id), u.State("OPEN"), u.ClosedAtIsNil()).
		Order(ent.Desc(u.FieldID)).First(ctx)
	if err != nil {
		return "", err
	}
	if !usable(used) {
		return "", roles.ErrNotFound
	}
	raw, err := store.Keys.verify(row)
	if err != nil {
		return "", errSecret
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
	var refs struct {
		Offer int64 `json:"offer,string"`
	}
	if json.Unmarshal(e.Row.Form, &refs) != nil || refs.Offer <= 0 || store.Keys == nil {
		return per.EntryArrangement{}, roles.ErrNotFound
	}
	row, err := tx.HcmPerSecret.Query().Where(s.ID(refs.Offer), s.TenantID(e.Row.TenantID), s.CaseID(e.Row.CaseID), s.Item("OFFER"),
		s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).ForShare().Only(ctx)
	if err != nil {
		return per.EntryArrangement{}, err
	}
	used, err := tx.HcmPerRetention.Query().Where(u.TenantID(e.Row.TenantID), u.BookID(e.Row.BookID), u.CaseID(e.Row.CaseID),
		u.SubjectKey(e.Row.SubjectKey), u.CompanyKey(e.Row.CompanyKey), u.SecretID(refs.Offer), u.State("OPEN"), u.ClosedAtIsNil()).First(ctx)
	if err != nil {
		return per.EntryArrangement{}, err
	}
	if !usable(used) {
		return per.EntryArrangement{}, roles.ErrNotFound
	}
	raw, err := store.Keys.verify(row)
	if err != nil {
		return per.EntryArrangement{}, errSecret
	}
	defer clear(raw)
	return projectOffer(raw)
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
func (e SelfEntry) Plan(ctx context.Context, tx *ent.Tx) (perstore.EntryPlan, error) {
	stage := e.Form.Stage
	if e.Row.PersonID == nil {
		if stage != "FILL" && stage != "SUPPLEMENT" {
			return perstore.EntryPlan{Stage: stage}, nil
		}
		return perstore.EntryPlan{Stage: stage, Collect: returns(e.Form.Content.Returns)}, nil
	}
	profile, err := e.profile(ctx, tx)
	if err != nil {
		return perstore.EntryPlan{}, err
	}
	k := EntryProfileCheck{Operator: EntryOperator{Actor: e.Actor(), Binding: e.binding(), Person: e.Row.SubjectKey,
		At: time.Now().UTC()}, Revision: e.Row.RevisionID, Root: *e.Row.PersonID, Profile: profile, Materials: e.review}
	return k.LockedPlan(ctx, tx)
}

// profile 以本人共用资料现值和本单补交项构造差异。
func (e SelfEntry) profile(ctx context.Context, tx *ent.Tx) (perstore.EntryProfile, error) {
	out := perstore.EntryProfile{Stage: e.Form.Stage, WasShared: e.sharedUsed(), PreviousRequired: returns(e.Form.Content.Returns)}
	// 缺件按当前表单实际引用计算，照片与号码都须有合法版本。
	for _, key := range []string{"name", "phone", "identity.kind", "identity.number", "bank.name", "bank.number", "identity.photo", "bank.photo"} {
		if e.Form.Content.Fields[key].Ref <= 0 {
			out.Missing |= selfBit(key)
		}
	}
	rows, err := (ProfileWorkQuery{Tenant: e.Row.TenantID, Person: *e.Row.PersonID, At: time.Now().UTC()}).currentProfiles(ctx, tx)
	if err != nil {
		return perstore.EntryProfile{}, err
	}
	current := map[string]*ent.HcmPerProfile{}
	for _, row := range rows {
		for _, key := range sharedKeys(row.FieldCode) {
			current[key] = row
		}
	}
	for key, value := range e.Form.Content.Fields {
		if value.Source != "SHARED" {
			continue
		}
		bit, row := selfBit(key), current[key]
		if bit == 0 || row == nil || row.SecretID == nil || *row.SecretID != value.Ref || row.Edition != value.Edition {
			out.Changed |= bit
		}
	}
	return out, nil
}

// sharedUsed 本单此前已沿用共用资料。
func (e SelfEntry) sharedUsed() bool {
	for _, value := range e.Form.Content.Fields {
		if value.Source == "SHARED" {
			return true
		}
	}
	return false
}

// review 共用资料差异由 Profile.Changed 记录，这里只复核同一确认上下文。
func (e SelfEntry) review(_ context.Context, _ *ent.Tx, v EntryProfileCheck) error {
	if e.Row.PersonID == nil || v.Root != *e.Row.PersonID || v.Revision != e.Row.RevisionID {
		return roles.ErrConflict
	}
	return nil
}

// enforcePlan 本人保存前按锁内差异复核步骤，未送审时只作废相关核验。
func (e SelfEntry) enforcePlan(ctx context.Context, tx *ent.Tx) error {
	plan, err := e.Plan(ctx, tx)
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
	return scope.invalidateItems(ctx, tx, values)
}

// planKeys 将差异位映射到原核验项，联动范围由同一 EntryRecheck 展开。
func planKeys(items perstore.ProfileItems) []string {
	var keys []string
	if items&perstore.NameValue != 0 {
		keys = append(keys, "name")
	}
	if items&perstore.PhoneValue != 0 {
		keys = append(keys, "phone")
	}
	if items&perstore.IDValue != 0 {
		keys = append(keys, "identity.number")
	}
	if items&perstore.CardValue != 0 {
		keys = append(keys, "bank.number")
	}
	if items&perstore.IDPhoto != 0 {
		keys = append(keys, "identity.photo")
	}
	if items&perstore.CardPhoto != 0 {
		keys = append(keys, "bank.photo")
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
	var out SelfPhotos
	ids := map[int64]int64{}
	for _, file := range e.Form.Content.Originals.Files {
		switch file.Category {
		case "ID_FRONT", "ID_BOTH":
			out.Front = file.ID
		case "ID_BACK":
			out.Back = file.ID
		case "ID_INFO":
			out.Page = file.ID
		}
		if file.ID > 0 {
			ids[file.ID] = file.Secret
		}
	}
	out.Both = e.Form.Content.Originals.Confirmed
	if e.Form.Content.Card.ID > 0 {
		out.Card = e.Form.Content.Card.ID
		ids[out.Card] = e.Form.Content.Card.Secret
	}
	for id, secret := range ids {
		if err := e.picture(ctx, tx, id, secret); err != nil {
			return SelfPhotos{}, err
		}
	}
	return out, nil
}

// picture 原件、密文和保留用途须同时属于本单当前版本。
func (e SelfEntry) picture(ctx context.Context, tx *ent.Tx, id, secret int64) error {
	ok, err := tx.HcmPerAsset.Query().Where(a.ID(id), a.TenantID(e.Row.TenantID), a.SupersededAtIsNil()).Exist(ctx)
	if err != nil {
		return err
	}
	if !ok || secret <= 0 {
		return roles.ErrConflict
	}
	ok, err = tx.HcmPerSecret.Query().Where(s.ID(secret), s.TenantID(e.Row.TenantID), s.CaseID(e.Row.CaseID), s.CipherNotNil(),
		s.EraseState("OPEN"), s.EraseEpoch(0), s.PurgedAtIsNil()).Exist(ctx)
	if err != nil || !ok {
		return roles.ErrNotFound
	}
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

// SaveValues 只密封本次掩码内的改动项，原单版本由同一事务复核。
func (e SelfEntry) SaveValues(ctx context.Context, tx *ent.Tx, store SecretRepo, command int64, values map[string]string) error {
	if e.Row.PersonID != nil && e.Form.Content.Revision != 0 {
		// 已转正式档案的单据不再接收普通值改写，只能补交原件。
		return roles.ErrForbidden
	}
	if err := e.enforcePlan(ctx, tx); err != nil {
		return err
	}
	store.Session = e.Actor()
	m := EntryMaterials{Store: store, Command: command,
		Write: SelfWrite{Session: e.Scope(), Target: e.Form.Target, At: time.Now().UTC(), Store: store}}
	return m.Save(ctx, tx, values)
}

// Scope 重新构造专用会话凭据，不能从页面取用户或成员。
func (e SelfEntry) Scope() identity.EntryScope {
	return identity.EntryScope{Tenant: uint32(e.Row.TenantID), Book: e.Row.BookID, User: uint32(e.Access.UserID),
		Member: uint32(e.Access.MemberID), Binding: e.binding(), Epoch: e.Access.Epoch, Case: e.Row.CaseID,
		Access: e.Access.ID, Version: e.Access.Version}
}

// Declare 落本人真实性证据并切步，证据与原单版本同一事务。
func (e SelfEntry) Declare(ctx context.Context, tx *ent.Tx, store SecretRepo, command int64, confirm map[string]int64) error {
	now := time.Now().UTC()
	session := e.Scope()
	if session.Binding <= 0 || session.User == 0 || session.Member == 0 {
		return roles.ErrForbidden
	}
	if err := e.enforcePlan(ctx, tx); err != nil {
		return err
	}
	proof, err := tx.HcmPerEvidence.Create().SetTenantID(e.Row.TenantID).SetBookID(e.Row.BookID).SetRevisionID(e.Row.RevisionID).
		SetCommandID(command).SetMemberID(int64(session.Member)).SetBindingID(session.Binding).SetActorKey(e.Row.SubjectKey).
		SetEventKey("ENTRY_TRUTH").SetEdition(e.Row.Version).SetBasis([]byte(`{"truth":true}`)).SetDigest(e.Row.BasisDigest).Save(ctx)
	if err != nil {
		return err
	}
	return SaveEntryForm(ctx, tx, SelfWrite{Session: session, Target: e.Form.Target, Store: store, At: now, Digest: e.Row.BasisDigest,
		Confirm: confirm, Submit: true, Truth: proof.ID, Command: command})
}

// ProxyAnswer 本人对代录内容的当前结论只取本修订最新证据。
func (e SelfEntry) ProxyAnswer(ctx context.Context, tx *ent.Tx) (string, error) {
	if e.Row.FillMode != "PROXY" {
		return "", nil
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
	case "DISPUTED":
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
	if category == "BANK_CARD" {
		return c.Card.Edition + 1
	}
	if c.Originals.Other {
		if sequence > 0 && int(sequence) <= len(c.Originals.Files) {
			return c.Originals.Files[sequence-1].Edition + 1
		}
		return 1
	}
	for _, file := range c.Originals.Files {
		if file.Category == category {
			return file.Edition + 1
		}
	}
	return 1
}

// SaveAnswer 本人确认或报错，说明密封后只以引用进入证据。
func (e SelfEntry) SaveAnswer(ctx context.Context, tx *ent.Tx, store SecretRepo, command int64, action, reason string, checked []string) error {
	if e.Row.FillMode != "PROXY" {
		return roles.ErrConflict
	}
	used := entryUse(e.Row, command, "proxy.dispute")
	// 代录说明沿用统一用途前缀，便于原经办与核实人按同一口径读取。
	used.Scope = "entry/proxy"
	var ref int64
	if action == "DISPUTE" {
		store.Session = e.Actor()
		sealed, err := store.Write(ctx, tx, SecretWrite{Use: used, Item: "REASON", Plain: []byte(reason)})
		if err != nil {
			return err
		}
		ref = sealed.ID
	}
	cmd, err := tx.HcmCommand.Get(ctx, command)
	if err != nil {
		return err
	}
	event := perstore.ProxyEvent{Command: cmd, Action: per.ProxyAction{Kind: action, ReasonRef: ref, Checked: checked},
		Actor: flow.Actor{MemberID: uint32(e.Access.MemberID), BindingID: e.binding(), PersonKey: e.Row.SubjectKey}}
	return event.Append(ctx, tx, e.Row)
}
