// 资料更正同名核对来源：按本单姓名与现行证件标记查候选，只交候选独立副本。
package data

import (
	"context"
	"encoding/json"
	"sort"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	identifier "go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	person "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	profile "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	review "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	secret "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	revision "go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// profileNamePayload 只读审批载荷中的受控引用，不取客户端字段。
type profileNamePayload struct {
	Profile *struct {
		Field  string `json:"Field"`
		Person int64  `json:"Person"`
		Secret int64  `json:"Secret"`
	} `json:"Profile"`
}

// ProfileNameState 当前资料更正查重结果及整组摘要。
type ProfileNameState struct {
	State        string               // NONE、UNIQUE、CANDIDATES 或 CONFLICT
	Digest       string               // 整组候选摘要
	CandidateIDs []int64              // 候选人员号升序
	People       []*ent.HcmPerPerson  // 候选人员
	Rows         []perstore.Candidate // 候选全集
}

// profileNameSource 资料更正来源适配器。
type profileNameSource struct{}

// Query 从本单新姓名与本人现行证件重建受控查重条件，排除本人根。
func (profileNameSource) Query(ctx context.Context, tx *ent.Tx, in NameSourceInput) (CandidateQuery, error) {
	return profileNameQuery(ctx, tx, in.Docket, in.Store)
}

// Candidates 按同一锁内全集重建整组摘要，和首次派发保持同源。
func (profileNameSource) Candidates(ctx context.Context, tx *ent.Tx, in NameSourceInput, q CandidateQuery) (perstore.CandidateSet, error) {
	cands, err := LockCandidates(ctx, tx, q)
	if err != nil {
		return perstore.CandidateSet{}, err
	}
	return entryNameSet(ctx, tx, entrySetInput{Docket: in.Docket, Cands: cands, At: in.At})
}

// Originals 同名核对只交候选独立副本，申请人新名证明不混入候选原件集。
func (profileNameSource) Originals(ctx context.Context, tx *ent.Tx, in NameSourceInput, v per.ViewRoute) ([]per.Original, error) {
	k, d := in.Command, in.Docket
	if in.Review == nil || d == nil || d.MatchEpoch != k.Set.Epoch || d.OwnerEpoch != v.OwnerEpoch || d.BasisDigest != k.Set.Basis {
		return nil, roles.ErrConflict
	}
	file, err := k.candidateFile(ctx, tx, v)
	if err != nil {
		return nil, err
	}
	return []per.Original{file}, nil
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
	name, err := profileDecryptedName(ctx, tx, store, d.TenantID, profileRef.Person, profileRef.Secret)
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
func profileNameRef(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (*struct {
	Field  string `json:"Field"`
	Person int64  `json:"Person"`
	Secret int64  `json:"Secret"`
}, error) {
	row, err := tx.HcmRevision.Query().Where(revision.ID(d.RevisionID), revision.TenantID(d.TenantID), revision.BookID(d.BookID)).Only(ctx)
	if err != nil {
		return nil, roles.ErrConflict
	}
	var body profileNamePayload
	if json.Unmarshal(row.Payload, &body) != nil || body.Profile == nil || body.Profile.Field != "NAME" ||
		body.Profile.Person <= 0 || body.Profile.Secret <= 0 || body.Profile.Person != *d.PersonID {
		return nil, roles.ErrConflict
	}
	return body.Profile, nil
}

// profileDecryptedName 只打开本单本人的姓名密文，清除状态或密文缺失都停止。
func profileDecryptedName(ctx context.Context, tx *ent.Tx, store SecretRepo, tenant, personID, secretID int64) (string, error) {
	row, err := tx.HcmPerSecret.Query().Where(secret.TenantID(tenant), secret.ID(secretID), secret.PersonID(personID),
		secret.Item("NAME"), secret.PurgedAtIsNil(), secret.EraseState("OPEN"), secret.CipherNotNil()).Only(ctx)
	if err != nil {
		return "", roles.ErrConflict
	}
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
	ident, err := tx.HcmPerIdentifier.Query().Where(identifier.TenantID(tenant), identifier.PersonID(personID),
		identifier.Kind("VERIFIED"), identifier.ReplacedByIsNil(), identifier.ValueKey(*sec.Marker)).Only(ctx)
	if err != nil || ident.Namespace == "" {
		return "", "", roles.ErrConflict
	}
	return ident.Namespace, *sec.Marker, nil
}

// ProfileNameCheck 重算当前候选、整组摘要和判定，不写入证据或任务。
func ProfileNameCheck(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, store SecretRepo, at time.Time) (ProfileNameState, error) {
	q, err := profileNameQuery(ctx, tx, d, store)
	if err != nil {
		return ProfileNameState{}, err
	}
	cands, err := LockCandidates(ctx, tx, q)
	if err != nil {
		return ProfileNameState{}, err
	}
	set, err := entryNameSet(ctx, tx, entrySetInput{Docket: d, Cands: cands, At: at})
	if err != nil {
		return ProfileNameState{}, err
	}
	out := ProfileNameState{Digest: set.Digest(), Rows: cands}
	if len(cands) == 0 {
		out.State = "NONE"
		out.CandidateIDs = []int64{}
		return out, nil
	}
	ids, strong, weak := candidateIDs(cands)
	people, err := tx.HcmPerPerson.Query().Where(person.TenantID(d.TenantID), person.IDIn(ids...)).Order(ent.Asc(person.FieldID)).All(ctx)
	if err != nil || len(people) != len(ids) {
		return ProfileNameState{}, roles.ErrConflict
	}
	state, _ := per.ClassifyMatch(strong, weak)
	out.State, out.CandidateIDs, out.People = state, ids, people
	return out, nil
}

// SettleProfileNames 在提交或重派事务写当前代空组/整组证据并派共用同名任务。
func (r SecretRepo) SettleProfileNames(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, command int64, at time.Time) error {
	if r.Keys == nil || tx == nil || d == nil || command <= 0 {
		return roles.ErrConflict
	}
	if _, err := tx.HcmCommand.Get(ctx, command); err != nil {
		return roles.ErrConflict
	}
	done, err := r.namesRecorded(ctx, tx, d)
	if err != nil || done {
		return err
	}
	state, err := ProfileNameCheck(ctx, tx, d, r, at)
	if err != nil {
		return err
	}
	if state.State == "UNIQUE" || state.State == "CONFLICT" {
		return roles.ErrConflict
	}
	owner, err := currentOwner(ctx, tx, d)
	if err != nil {
		return err
	}
	actor := flow.Actor{MemberID: uint32(d.OwnerMember), BindingID: d.OwnerBindingID, PersonKey: owner.personKey}
	in := nameSubmit{Docket: d, Actor: actor, Command: command, At: at}
	if state.State == "CANDIDATES" {
		hit := nameHit{match: EntryNameMatch{State: "CANDIDATES", People: state.People}, cands: state.Rows}
		if err = r.dispatchNames(ctx, tx, in, hit); err != nil {
			return err
		}
	}
	return r.firstNames(ctx, tx, in, EntryNameMatch{State: state.State, People: state.People})
}

// RefreshProfileNames 候选组变化时作废旧组、升代并重建，不改变原审批步骤。
func (r SecretRepo) RefreshProfileNames(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, at time.Time) (bool, error) {
	if r.Keys == nil || tx == nil || d == nil {
		return false, roles.ErrConflict
	}
	state, err := ProfileNameCheck(ctx, tx, d, r, at)
	if err != nil {
		return false, err
	}
	if state.State == "UNIQUE" || state.State == "CONFLICT" {
		return false, roles.ErrConflict
	}
	rows, err := activeProfileNames(ctx, tx, d)
	if err != nil {
		return false, err
	}
	if state.State == "NONE" {
		if len(rows) == 0 {
			return false, nil
		}
		return true, r.refreshProfileNames(ctx, tx, d, rows, at)
	}
	if sameProfileNames(rows, state) {
		return false, nil
	}
	return true, r.refreshProfileNames(ctx, tx, d, rows, at)
}

// refreshProfileNames 旧组逐行失效关池，升代后按最新候选重写证据和任务。
func (r SecretRepo) refreshProfileNames(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, rows []*ent.HcmPerReview, at time.Time) error {
	if len(rows) > 0 {
		ids := make([]int64, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		if err := tx.HcmPerReview.Update().Where(review.TenantID(d.TenantID), review.BookID(d.BookID), review.IDIn(ids...), review.StateNEQ("INVALID")).
			SetState("INVALID").SetUpdatedAt(at).AddVersion(1).Exec(ctx); err != nil {
			return err
		}
		if err := tx.HcmPerTaskPool.Update().Where(pool.TenantID(d.TenantID), pool.BookID(d.BookID), pool.ReviewIDIn(ids...), pool.ClosedAtIsNil()).
			SetClosedAt(at).SetUpdatedAt(at).AddVersion(1).Exec(ctx); err != nil {
			return err
		}
	}
	command, err := profileNameCommand(ctx, tx, d)
	if err != nil {
		return err
	}
	epoch := d.MatchEpoch + 1
	if _, err = tx.HcmPerDocket.UpdateOneID(d.ID).SetMatchEpoch(epoch).SetUpdatedAt(at).AddVersion(1).Save(ctx); err != nil {
		return err
	}
	d.MatchEpoch, d.Version = epoch, d.Version+1
	return r.SettleProfileNames(ctx, tx, d, command, at)
}

// activeProfileNames 当前有效组，已作废旧代不再参与比对。
func activeProfileNames(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) ([]*ent.HcmPerReview, error) {
	return tx.HcmPerReview.Query().Where(review.TenantID(d.TenantID), review.BookID(d.BookID), review.RevisionID(d.RevisionID),
		review.Kind("NAME"), review.StateNEQ("INVALID")).Order(ent.Asc(review.FieldCandidateID), ent.Asc(review.FieldID)).All(ctx)
}

// sameProfileNames 人数、候选号和整组摘要全部一致才视为同组。
func sameProfileNames(rows []*ent.HcmPerReview, state ProfileNameState) bool {
	if len(rows) != len(state.CandidateIDs) || state.Digest == "" {
		return false
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		if row.CandidateID == nil || row.SetDigest == nil || *row.SetDigest != state.Digest {
			return false
		}
		ids = append(ids, *row.CandidateID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for i := range ids {
		if ids[i] != state.CandidateIDs[i] {
			return false
		}
	}
	return true
}

// profileNameCommand 复用提交命令记入新代证据，缺原始命令即拒绝重派。
func profileNameCommand(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (int64, error) {
	rows, err := tx.HcmPerEvidence.Query().Where(ev.TenantID(d.TenantID), ev.BookID(d.BookID), ev.RevisionID(d.RevisionID),
		ev.EventKey("NAME_SET")).Order(ent.Desc(ev.FieldID)).Limit(1).All(ctx)
	if err == nil && len(rows) == 1 && rows[0].CommandID > 0 {
		return rows[0].CommandID, nil
	}
	return 0, roles.ErrConflict
}
