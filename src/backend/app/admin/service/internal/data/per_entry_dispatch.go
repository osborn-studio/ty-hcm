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

// NameDispatch 本单锁内重读的现任经办与候选组，供目录选择核对来源。
type NameDispatch struct {
	Docket *ent.HcmPerDocket     // 当前原单
	Set    perstore.CandidateSet // 候选全集
	At     time.Time             // 提交时刻
}

// NameReviewers 由目录按锁内现任经办选出候选核对人，未安装即不派发。
type NameReviewers func(ctx context.Context, tx *ent.Tx, in NameDispatch) ([]perstore.NameSource, error)

// nameHit 同一次锁内查重的判定和候选全集。
type nameHit struct {
	match EntryNameMatch       // 查重判定
	cands []perstore.Candidate // 候选全集
}

// dispatchWork 一次提交内的候选、经办和派发结果。
type dispatchWork struct {
	repo   SecretRepo
	ctx    context.Context
	tx     *ent.Tx
	in     nameSubmit
	hit    nameHit
	owner  ownerState
	copies *nameCopyBatch
	set    perstore.CandidateSet
	state  string
	src    []perstore.NameSource
}

// dispatchNames 候选全集来自同一次锁内查重，行与任务池按当前代一次写入。
func (r SecretRepo) dispatchNames(ctx context.Context, tx *ent.Tx, in nameSubmit, hit nameHit) error {
	if hit.match.State != "CANDIDATES" || len(hit.match.People) == 0 {
		return nil
	}
	owner, err := currentOwner(ctx, tx, in.Docket)
	if err != nil {
		return err
	}
	// 候选旧件先生成本任务独立副本，照片状态随同一代冻结。
	copies, err := loadNameCopyBatch(ctx, tx, in.Docket, hit.match.People)
	if err != nil {
		return err
	}
	for i := range hit.cands {
		if copies.has(hit.cands[i].ID) {
			hit.cands[i].Photo = "AVAILABLE"
		}
	}
	w := &dispatchWork{repo: r, ctx: ctx, tx: tx, in: in, hit: hit, owner: owner, copies: copies}
	// 摘要必须包含候选的现行工作，和后续核对重建保持同源。
	if err = w.prepare(); err != nil {
		return err
	}
	return w.write()
}

// prepare 先算摘要再定来源，失权时只写挂起不阻塞提交。
func (w *dispatchWork) prepare() error {
	set, err := w.dispatchSet()
	if err != nil {
		return err
	}
	w.set = set
	w.state, w.src, err = w.sources()
	return err
}

// dispatchSet 候选的现行工作和归并别名都进同一摘要。
func (w *dispatchWork) dispatchSet() (perstore.CandidateSet, error) {
	d := w.in.Docket
	q := ProfileWorkQuery{Tenant: d.TenantID, At: w.in.At}
	if err := q.nameWorks(w.ctx, w.tx, w.hit.cands); err != nil {
		return perstore.CandidateSet{}, err
	}
	aliases, err := tenantAliases(w.ctx, w.tx, d.TenantID)
	if err != nil {
		return perstore.CandidateSet{}, err
	}
	set := w.buildSet(aliases)
	if set.Digest() == "" {
		return perstore.CandidateSet{}, roles.ErrConflict
	}
	return set, nil
}

// buildSet 只把本单、经办和候选相关人员带入组摘要。
func (w *dispatchWork) buildSet(aliases map[string]string) perstore.CandidateSet {
	d, owner := w.in.Docket, w.owner
	handler := owner.personKey
	if !owner.valid {
		handler = d.SubjectKey
	}
	set := perstore.CandidateSet{Tenant: d.TenantID, Book: d.BookID, Revision: d.RevisionID, Binding: d.OwnerBindingID,
		Epoch: d.MatchEpoch, Basis: d.BasisDigest, Subject: d.SubjectKey, Handlers: []string{handler}, Rows: w.hit.cands}
	keys := append([]string{d.SubjectKey, handler}, set.Handlers...)
	for _, v := range w.hit.cands {
		keys = append(keys, v.Person, v.Owner)
	}
	set.Aliases = takeoverAliases(keys, aliases)
	return set
}

// sources 现任经办停用、换绑或失权时不再找来源，由接手重派。
func (w *dispatchWork) sources() (string, []perstore.NameSource, error) {
	if w.owner.valid && w.repo.Reviewers != nil {
		rows, err := w.repo.Reviewers(w.ctx, w.tx, NameDispatch{Docket: w.in.Docket, Set: w.set, At: w.in.At})
		if err != nil {
			return "", nil, err
		}
		if len(rows) > 0 {
			return "PENDING", rows, nil
		}
	}
	return "BLOCKED", nil, nil
}

// write 本代候选行逐个按冻结点写入，来源为空时只留挂起。
func (w *dispatchWork) write() error {
	d, actor := w.in.Docket, w.owner.personKey
	if actor == "" {
		actor = d.SubjectKey
	}
	for _, person := range w.hit.match.People {
		if err := w.row(person, actor); err != nil {
			return err
		}
	}
	return nil
}

// row 候选按当前代次和摘要写入，任务池逐条登记来源。
func (w *dispatchWork) row(person *ent.HcmPerPerson, actor string) error {
	d, owner := w.in.Docket, w.owner
	row, err := w.tx.HcmPerReview.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(d.RevisionID).
		SetMemberID(owner.member).SetBindingID(d.OwnerBindingID).SetActorKey(actor).SetCommandID(w.in.Command).
		SetKind("NAME").SetObjectKey(person.PersonNo).SetCandidateID(person.ID).SetMatchEpoch(d.MatchEpoch).
		SetSetDigest(w.set.Digest()).SetBasisDigest(d.BasisDigest).SetGeneration(int32(d.MatchEpoch)).SetState(w.state).Save(w.ctx)
	if err != nil {
		return err
	}
	// 有可用旧件的候选复制本任务独立原件，核对人只按本任务看件。
	if w.copies.has(person.ID) {
		if err = w.copies.copy(w.ctx, w.tx, w.repo, d, person, row.ID, w.in.Command); err != nil {
			return err
		}
		if err = w.tx.HcmPerReview.UpdateOne(row).SetPhotoState("AVAILABLE").Exec(w.ctx); err != nil {
			return err
		}
	}
	for _, src := range w.src {
		if err = w.pool(row, src); err != nil {
			return err
		}
	}
	return nil
}

// pool 同一候选的每个来源一条任务池，不设默认处理人。
func (w *dispatchWork) pool(row *ent.HcmPerReview, src perstore.NameSource) error {
	return w.tx.HcmPerTaskPool.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetReviewID(row.ID).SetGeneration(row.Generation).
		SetMemberID(int64(src.Actor.MemberID)).SetBindingID(src.Actor.BindingID).SetActorKey(src.Actor.PersonKey).
		SetSourceKey(src.Source).SetBasisDigest(src.Digest).Exec(w.ctx)
}

// FirstNameSet 首次派发与 HR 回读共用同一摘要口径。
func (r SecretRepo) FirstNameSet(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, cands []perstore.Candidate, at time.Time) (perstore.CandidateSet, error) {
	owner, err := currentOwner(ctx, tx, d)
	if err != nil {
		return perstore.CandidateSet{}, err
	}
	w := &dispatchWork{repo: r, ctx: ctx, tx: tx, in: nameSubmit{Docket: d, At: at}, hit: nameHit{cands: cands}, owner: owner}
	return w.dispatchSet()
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
	return mergeAliases(rows)
}

// mergeAliases 只接受已生效归并且有目标键的别名。
func mergeAliases(rows []*ent.HcmPerPerson) (map[string]string, error) {
	names := map[int64]string{}
	for _, r := range rows {
		names[r.ID] = r.PersonKey
	}
	// 只有生效归并才映射到目标自然人键。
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
