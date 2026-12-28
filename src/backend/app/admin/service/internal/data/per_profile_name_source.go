// 资料更正同名核对来源：按本单姓名与现行证件标记查候选，只交候选独立副本。
package data

import (
	"context"
	"encoding/json"

	"go-wind-admin/app/admin/service/internal/data/ent"
	identifier "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	profile "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	secret "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	revision "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// profileNamePayload 只读审批载荷中的受控引用，不取客户端字段。
type profileNamePayload struct {
	Profile *profileNameChange // 修订中的姓名更正引用
}

// profileNameChange 仅限已密封的修订载荷引用。
type profileNameChange struct {
	Field  string // 资料项
	Person int64  // 原单本人
	Secret int64  // 新值密文号
}

// ProfileNameSource 资料更正来源适配器。
type ProfileNameSource struct{}

// Query 从本单新姓名与本人现行证件重建受控查重条件，排除本人根。
func (ProfileNameSource) Query(ctx context.Context, tx *ent.Tx, in NameSourceInput) (CandidateQuery, error) {
	return profileNameQuery(ctx, tx, in.Docket, in.Store)
}

// Candidates 按同一锁内全集重建整组摘要，和首次派发保持同源。
func (ProfileNameSource) Candidates(ctx context.Context, tx *ent.Tx, in NameSourceInput, q CandidateQuery) (perstore.CandidateSet, error) {
	return (entryNameSource{}).Candidates(ctx, tx, in, q)
}

// Originals 同名核对只交候选独立副本，申请人新名证明不混入候选原件集。
func (ProfileNameSource) Originals(ctx context.Context, tx *ent.Tx, in NameSourceInput, v per.ViewRoute) ([]per.Original, error) {
	k, d := in.Command, in.Docket
	if in.Review == nil || d == nil || d.MatchEpoch != k.Set.Epoch || d.OwnerEpoch != v.OwnerEpoch || d.BasisDigest != k.Set.Basis {
		return nil, roles.ErrConflict
	}
	state := candidatePhotoState(k.Set, k.Check.Candidate)
	if state == "NEVER" || state == "PURGED" {
		return profileNameDocument(ctx, tx, d)
	}
	return k.candidateFiles(ctx, tx, v)
}

// profileNameQuery 校验本单姓名密文和本人现行证件标记，排除本人后查候选。
func profileNameQuery(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, store SecretRepo) (CandidateQuery, error) {
	var empty CandidateQuery
	if tx == nil || d == nil || store.Keys == nil || d.Kind != "IDENTITY" || d.PersonID == nil || *d.PersonID <= 0 {
		return empty, roles.ErrConflict
	}
	profileRef, err := profileNameRef(ctx, tx, d)
	if err != nil {
		return empty, err
	}
	// 同一企业本人名下的密文才能构建条件。
	name, err := profileRef.profileDecryptedName(ctx, tx, store, d.TenantID)
	if err != nil {
		return empty, err
	}
	kind, marker, err := profileDocumentMarker(ctx, tx, d.TenantID, profileRef.Person)
	if err != nil {
		return empty, err
	}
	return CandidateQuery{Tenant: d.TenantID, Name: name, Document: kind, Marker: marker, ExcludeRoot: profileRef.Person}, nil
}

// profileNameRef 读取本修订载荷的 NAME 变更引用并核原单人员一致。
func profileNameRef(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (*profileNameChange, error) {
	row, err := tx.HcmRevision.Query().Where(revision.ID(d.RevisionID), revision.TenantID(d.TenantID), revision.BookID(d.BookID)).Only(ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	return decodeProfileNameRef(row, d)
}

// decodeProfileNameRef 只允许当前本人本稿的姓名引用。
func decodeProfileNameRef(row *ent.HcmRevision, d *ent.HcmPerDocket) (*profileNameChange, error) {
	var body profileNamePayload
	if json.Unmarshal(row.Payload, &body) != nil || body.Profile == nil || body.Profile.Field != "NAME" ||
		body.Profile.Person <= 0 || body.Profile.Secret <= 0 || body.Profile.Person != *d.PersonID {
		return nil, roles.ErrConflict
	}
	return body.Profile, nil
}

// profileDecryptedName 只打开本单本人的姓名密文，清除状态或密文缺失都停止。
func (ref *profileNameChange) profileDecryptedName(ctx context.Context, tx *ent.Tx, store SecretRepo, tenant int64) (string, error) {
	row, err := tx.HcmPerSecret.Query().Where(secret.TenantID(tenant), secret.ID(ref.Secret), secret.PersonID(ref.Person),
		secret.Item("NAME"), secret.PurgedAtIsNil(), secret.EraseState("OPEN"), secret.CipherNotNil()).Only(ctx)
	if err != nil {
		return "", roles.ErrConflict
	}
	return profileClearName(store, row)
}

// profileClearName 密文完整性通过后才允许规范化姓名。
func profileClearName(store SecretRepo, row *ent.HcmPerSecret) (string, error) {
	raw, err := store.Keys.verify(row)
	defer clear(raw)
	if err != nil {
		return "", roles.ErrConflict
	}
	name, ok := per.ProfileText(string(raw), 120)
	if !ok {
		return "", roles.ErrConflict
	}
	return name, nil
}

// profileDocumentMarker 返回本人现行证件种类和已核匹配标记，不读取历史失效证件。
func profileDocumentMarker(ctx context.Context, tx *ent.Tx, tenant, personID int64) (string, string, error) {
	row, err := tx.HcmPerProfile.Query().Where(profile.TenantID(tenant), profile.PersonID(personID), profile.FieldCode("ID"),
		profile.ActiveUntilIsNil(), profile.SecretIDNotNil()).Only(ctx)
	if err != nil {
		return "", "", roles.ErrConflict
	}
	sec, err := tx.HcmPerSecret.Query().Where(secret.TenantID(tenant), secret.ID(*row.SecretID), secret.MarkerNotNil(),
		secret.PurgedAtIsNil(), secret.EraseState("OPEN")).Only(ctx)
	if err != nil {
		return "", "", roles.ErrConflict
	}
	// 证件标记必须仍由本人持有。
	ident, err := tx.HcmPerIdentifier.Query().Where(identifier.TenantID(tenant), identifier.PersonID(personID),
		identifier.Kind("VERIFIED"), identifier.ReplacedByIsNil(), identifier.ValueKey(*sec.Marker)).Only(ctx)
	if err != nil || ident.Namespace == "" {
		return "", "", roles.ErrConflict
	}
	return ident.Namespace, *sec.Marker, nil
}

// SettleProfileNames 复用共用派发、独立副本与空组证据，强证件冲突不能送审。
func (in NameSourceInput) SettleProfileNames(ctx context.Context, tx *ent.Tx, command int64) error {
	q, err := (ProfileNameSource{}).Query(ctx, tx, in)
	if err != nil {
		return err
	}
	match, cands, err := entryMatches(ctx, tx, q)
	if err != nil {
		return err
	}
	if match.State != "NONE" && match.State != "CANDIDATES" {
		return roles.ErrConflict
	}
	return in.dispatchProfile(ctx, tx, command, nameHit{match: match, cands: cands})
}

// dispatchProfile 经办以锁内现任为准，不能由核对人替代。
func (in NameSourceInput) dispatchProfile(ctx context.Context, tx *ent.Tx, command int64, hit nameHit) error {
	d := in.Docket
	owner, err := currentOwner(ctx, tx, d)
	if err != nil {
		return err
	}
	actor := flow.Actor{MemberID: uint32(d.OwnerMember), BindingID: d.OwnerBindingID, PersonKey: owner.personKey}
	sub := nameSubmit{Docket: d, Actor: actor, Command: command, At: in.At}
	if err = in.Store.dispatchNames(ctx, tx, sub, hit); err != nil {
		return err
	}
	return in.Store.firstNames(ctx, tx, sub, hit.match)
}
