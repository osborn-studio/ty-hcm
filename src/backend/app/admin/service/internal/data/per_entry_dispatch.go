// 首次送审在同一事务冻结同名候选并派给独立核对人，失权时留 BLOCKED。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	"go-wind-admin/app/admin/service/internal/data/ent/membership"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// NameReviewers 由目录按锁内现任经办选出候选核对人，未安装即不派发。
type NameReviewers func(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, set perstore.CandidateSet, at time.Time) ([]perstore.NameSource, error)

// dispatchNames 候选全集来自同一次锁内查重，行与任务池按当前代一次写入。
func (r SecretRepo) dispatchNames(ctx context.Context, tx *ent.Tx, in nameSubmit, m EntryNameMatch, cands []perstore.Candidate) error {
	if m.State != "CANDIDATES" || len(m.People) == 0 {
		return nil
	}
	d := in.Docket
	owner, err := currentOwner(ctx, tx, d)
	if err != nil {
		return err
	}
	copies, err := loadNameCopyBatch(ctx, tx, d, m.People)
	if err != nil {
		return err
	}
	for i := range cands {
		if copies.has(cands[i].ID) {
			cands[i].Photo = "AVAILABLE"
		}
	}
	set, err := r.firstNameSet(ctx, tx, d, cands, owner, in.At)
	if err != nil {
		return err
	}
	digest := set.Digest()
	if digest == "" {
		return roles.ErrConflict
	}
	var sources []perstore.NameSource
	// 现任经办停用、换绑或失权时不再找来源，交给接手重派。
	if owner.valid && r.Reviewers != nil {
		sources, err = r.Reviewers(ctx, tx, d, set, in.At)
		if err != nil {
			return err
		}
	}
	state := "PENDING"
	if len(sources) == 0 {
		state = "BLOCKED"
	}
	actorKey := owner.personKey
	if actorKey == "" {
		actorKey = d.SubjectKey
	}
	for _, person := range m.People {
		row, e := tx.HcmPerReview.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(d.RevisionID).
			SetMemberID(owner.member).SetBindingID(d.OwnerBindingID).SetActorKey(actorKey).SetCommandID(in.Command).
			SetKind("NAME").SetObjectKey(person.PersonNo).SetCandidateID(person.ID).SetMatchEpoch(d.MatchEpoch).
			SetSetDigest(digest).SetBasisDigest(d.BasisDigest).SetGeneration(int32(d.MatchEpoch)).SetState(state).Save(ctx)
		if e != nil {
			return e
		}
		if copies.has(person.ID) {
			if e = copies.copy(ctx, tx, r, d, person, row.ID, in.Command); e != nil {
				return e
			}
			if e = tx.HcmPerReview.UpdateOne(row).SetPhotoState("AVAILABLE").Exec(ctx); e != nil {
				return e
			}
		}
		for _, src := range sources {
			if e = tx.HcmPerTaskPool.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetReviewID(row.ID).SetGeneration(row.Generation).
				SetMemberID(int64(src.Actor.MemberID)).SetBindingID(src.Actor.BindingID).SetActorKey(src.Actor.PersonKey).
				SetSourceKey(src.Source).SetBasisDigest(src.Digest).Exec(ctx); e != nil {
				return e
			}
		}
	}
	return nil
}

// FirstNameSet 首次派发与 HR 回读共用同一摘要口径。
func (r SecretRepo) FirstNameSet(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, cands []perstore.Candidate, at time.Time) (perstore.CandidateSet, error) {
	owner, err := currentOwner(ctx, tx, d)
	if err != nil {
		return perstore.CandidateSet{}, err
	}
	return r.firstNameSet(ctx, tx, d, cands, owner, at)
}

// firstNameSet 摘要必须包含候选现行工作和归并链，后续核对才能复算。
func (r SecretRepo) firstNameSet(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, cands []perstore.Candidate, owner ownerState, at time.Time) (perstore.CandidateSet, error) {
	q := ProfileWorkQuery{Tenant: d.TenantID, At: at}
	if err := q.nameWorks(ctx, tx, cands); err != nil {
		return perstore.CandidateSet{}, err
	}
	aliases, err := tenantAliases(ctx, tx, d.TenantID)
	if err != nil {
		return perstore.CandidateSet{}, err
	}
	handler := owner.personKey
	if !owner.valid {
		handler = d.SubjectKey
	}
	set := perstore.CandidateSet{Tenant: d.TenantID, Book: d.BookID, Revision: d.RevisionID, Binding: d.OwnerBindingID,
		Epoch: d.MatchEpoch, Basis: d.BasisDigest, Subject: d.SubjectKey, Handlers: []string{handler}, Rows: cands}
	keys := append([]string{d.SubjectKey, handler}, set.Handlers...)
	for _, v := range cands {
		keys = append(keys, v.Person, v.Owner)
	}
	set.Aliases = takeoverAliases(keys, aliases)
	return set, nil
}

// ownerState 只取本单锁内重读的现任经办，不沿用提交员工身份。
type ownerState struct {
	userID    uint32
	member    int64
	personKey string
	valid     bool
}

// currentOwner 换绑、停用和结束都视为暂不可派，提交仍正常成功。
func currentOwner(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (ownerState, error) {
	b, err := tx.HcmPersonBinding.Get(ctx, d.OwnerBindingID)
	if ent.IsNotFound(err) {
		return ownerState{}, nil
	}
	if err != nil {
		return ownerState{}, err
	}
	o := ownerState{userID: uint32(b.UserID), member: d.OwnerMember, personKey: b.PersonKey, valid: b.EndedAt == nil && b.UserID > 0 && b.PersonKey != ""}
	// 绑定账号和成员必须同一人，以账号当前主成员为准。
	if o.valid {
		id, e := tx.Membership.Query().Where(membership.UserID(o.userID), membership.TenantID(uint32(d.TenantID)), membership.IsPrimary(true)).OnlyID(ctx)
		if e == nil {
			o.member = int64(id)
		} else if !ent.IsNotFound(e) {
			return ownerState{}, e
		}
	}
	return o, nil
}

// tenantAliases 与审批入口同源建立企业内归并链，缺失目标不能继续。
func tenantAliases(ctx context.Context, tx *ent.Tx, tenant int64) (map[string]string, error) {
	rows, err := tx.HcmPerPerson.Query().Where(p.TenantID(tenant)).
		Select(p.FieldID, p.FieldPersonKey, p.FieldCanonicalID, p.FieldState).All(ctx)
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	for _, r := range rows {
		names[r.ID] = r.PersonKey
	}
	out := map[string]string{}
	for _, r := range rows {
		if r.CanonicalID == nil {
			continue
		}
		key := names[*r.CanonicalID]
		if key == "" || r.State != "MERGED" {
			return nil, roles.ErrConflict
		}
		out[r.PersonKey] = key
	}
	return out, nil
}
