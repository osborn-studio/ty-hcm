// 首次送审在同一事务冻结同名候选并派给独立核对人，失权时留 BLOCKED。
package data

import (
	"context"
	"sort"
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
	w, err := r.newDispatch(ctx, tx, in, hit)
	if err != nil || w == nil {
		return err
	}
	return w.write()
}

// newDispatch 先准备本轮候选副本和来源，非候选状态返回空工作。
func (r SecretRepo) newDispatch(ctx context.Context, tx *ent.Tx, in nameSubmit, hit nameHit) (*dispatchWork, error) {
	if hit.match.State != "CANDIDATES" || len(hit.match.People) == 0 {
		return nil, nil
	}
	owner, err := currentOwner(ctx, tx, in.Docket)
	if err != nil {
		return nil, err
	}
	// 候选旧件先生成本任务独立副本，照片状态随同一代冻结。
	copies, err := loadNameCopyBatch(ctx, tx, in.Docket, hit.match.People)
	if err != nil {
		return nil, err
	}
	markDispatchPhotos(hit.cands, copies)
	w := &dispatchWork{repo: r, ctx: ctx, tx: tx, in: in, hit: hit, owner: owner, copies: copies}
	if err = w.prepare(); err != nil {
		return nil, err
	}
	return w, nil
}

// markDispatchPhotos 用本批旧件状态覆盖候选照片状态，保持与后续重建同源。
func markDispatchPhotos(cands []perstore.Candidate, copies *nameCopyBatch) {
	for i := range cands {
		if st := copies.state(cands[i].ID); st != "" {
			cands[i].Photo = st
		}
	}
}

// prepare 先算摘要再定来源，失权时只写挂起不阻塞提交。
func (w *dispatchWork) prepare() error {
	set, err := w.dispatchSet()
	if err != nil {
		return err
	}
	// 摘要与来源同一事务冻结，提交人不能补写候选或指定处理人。
	w.set = set
	w.state, w.src, err = w.sources()
	return err
}

// dispatchSet 候选的现行工作和整条经办链都进同一摘要。
func (w *dispatchWork) dispatchSet() (perstore.CandidateSet, error) {
	set, err := entryNameSet(w.ctx, w.tx, entrySetInput{Docket: w.in.Docket, Aliases: w.in.aliases, Cands: w.hit.cands, At: w.in.At})
	if err != nil {
		return perstore.CandidateSet{}, err
	}
	if set.Digest() == "" {
		return perstore.CandidateSet{}, roles.ErrConflict
	}
	return set, nil
}

// sources 现任经办停用、换绑或失权时不再找来源，由接手重派。
func (w *dispatchWork) sources() (string, []perstore.NameSource, error) {
	if !w.owner.valid || w.repo.Reviewers == nil {
		return "BLOCKED", nil, nil
	}
	rows, err := w.repo.Reviewers(w.ctx, w.tx, NameDispatch{Docket: w.in.Docket, Set: w.set, At: w.in.At})
	if err != nil {
		return "", nil, err
	}
	if len(rows) == 0 {
		return "BLOCKED", nil, nil
	}
	return "PENDING", rows, nil
}

// write 本代候选行逐个按冻结点写入，来源为空时只留挂起。
func (w *dispatchWork) write() error {
	actor := w.owner.personKey
	if actor == "" {
		actor = w.in.Docket.SubjectKey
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
	row, err := w.createRow(person, actor)
	if err != nil {
		return err
	}
	in := reviewPhotoInput{repo: w.repo, d: w.in.Docket, person: person, row: row, copies: w.copies, cmd: w.in.Command}
	if err = saveReviewPhoto(w.ctx, w.tx, in); err != nil {
		return err
	}
	return writeNamePools(w.ctx, w.tx, row, w.src)
}

// createRow 核对行的经办身份只取锁内现任或原单主体，不沿用提交员工。
func (w *dispatchWork) createRow(person *ent.HcmPerPerson, actor string) (*ent.HcmPerReview, error) {
	d, owner := w.in.Docket, w.owner
	return w.tx.HcmPerReview.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(d.RevisionID).
		SetMemberID(owner.member).SetBindingID(d.OwnerBindingID).SetActorKey(actor).SetCommandID(w.in.Command).
		SetKind("NAME").SetObjectKey(person.PersonNo).SetCandidateID(person.ID).SetMatchEpoch(d.MatchEpoch).
		SetSetDigest(w.set.Digest()).SetBasisDigest(d.BasisDigest).SetGeneration(int32(d.MatchEpoch)).SetState(w.state).Save(w.ctx)
}

// reviewPhotoInput 核对行照片状态与候选独立副本的同一批输入。
type reviewPhotoInput struct {
	repo   SecretRepo
	d      *ent.HcmPerDocket
	person *ent.HcmPerPerson
	row    *ent.HcmPerReview
	copies *nameCopyBatch
	cmd    int64
}

// saveReviewPhoto 只在有旧件状态时复制副本或记录缺件依据。
func saveReviewPhoto(ctx context.Context, tx *ent.Tx, in reviewPhotoInput) error {
	state := in.copies.state(in.person.ID)
	if state == "" {
		return nil
	}
	if state == "AVAILABLE" {
		run := nameCopyRun{repo: in.repo, target: in.d, person: in.person, review: in.row.ID, command: in.cmd}
		if err := in.copies.copy(ctx, tx, run); err != nil {
			return err
		}
	}
	return tx.HcmPerReview.UpdateOne(in.row).SetPhotoState(state).Exec(ctx)
}

// writeNamePools 同一候选的每个来源一条任务池，不设默认处理人。
func writeNamePools(ctx context.Context, tx *ent.Tx, row *ent.HcmPerReview, sources []perstore.NameSource) error {
	for _, src := range sources {
		// 池只绑定当前代次和来源，不能由页面指定办理人。
		if err := tx.HcmPerTaskPool.Create().SetTenantID(row.TenantID).SetBookID(row.BookID).SetReviewID(row.ID).SetGeneration(row.Generation).
			SetMemberID(int64(src.Actor.MemberID)).SetBindingID(src.Actor.BindingID).SetActorKey(src.Actor.PersonKey).
			SetSourceKey(src.Source).SetBasisDigest(src.Digest).Exec(ctx); err != nil {
			return err
		}
	}
	return nil
}

// NameReviewWrite 重派当前代核对组的已冻结输入，来源可以为空表示挂起。
type NameReviewWrite struct {
	Docket  *ent.HcmPerDocket     // 当前原单
	Set     perstore.CandidateSet // 已冻结晶组
	Sources []perstore.NameSource // 当前合格来源
	Cmd     int64                 // 触发命令
	At      time.Time             // 本次时刻
}

// WriteNameReviews 按已冻结的整组和来源写当前代核对行及任务池，候选旧件同时复制。
func (r SecretRepo) WriteNameReviews(ctx context.Context, tx *ent.Tx, in NameReviewWrite) error {
	if !in.valid(tx) {
		return roles.ErrConflict
	}
	owner, err := currentOwner(ctx, tx, in.Docket)
	if err != nil {
		return err
	}
	// 人员、旧件和经办同一事务读取，缺任一候选整笔拒绝。
	people, err := namePeople(ctx, tx, in.Docket, in.Set.Rows)
	if err != nil {
		return err
	}
	copies, err := loadNameCopyBatch(ctx, tx, in.Docket, people)
	if err != nil {
		return err
	}
	return r.writeNamePeople(ctx, tx, in, nameWriteBatch{people: people, copies: copies, owner: owner})
}

// valid 校验重派输入与当前原单代次一致。
func (in NameReviewWrite) valid(tx *ent.Tx) bool {
	return tx != nil && in.Docket != nil && in.Cmd > 0 && !in.At.IsZero() && len(in.Set.Rows) > 0 &&
		in.Set.Digest() != "" && in.Set.Epoch == in.Docket.MatchEpoch
}

// nameWriteBatch 一次重派共用的人员、旧件和现任经办。
type nameWriteBatch struct {
	people []*ent.HcmPerPerson
	copies *nameCopyBatch
	owner  ownerState
}

// writeNamePeople 逐个候选落核对行、照片状态和来源池。
func (r SecretRepo) writeNamePeople(ctx context.Context, tx *ent.Tx, in NameReviewWrite, b nameWriteBatch) error {
	state := "PENDING"
	if len(in.Sources) == 0 {
		state = "BLOCKED"
	}
	actor := b.owner.personKey
	if actor == "" {
		actor = in.Docket.SubjectKey
	}
	spec := nameRowSpec{cmd: in.Cmd, state: state, owner: b.owner, actor: actor}
	for _, person := range b.people {
		// 每个候选的原档号、姓名和版本来自本代冻结组。
		row := nameRowWrite{repo: r, d: in.Docket, person: person, set: in.Set, sources: in.Sources, copies: b.copies, spec: spec}
		if err := r.writeNameRow(ctx, tx, row); err != nil {
			return err
		}
	}
	return nil
}

// nameRowSpec 同一批核对行共用的命令、状态和锁内经办。
type nameRowSpec struct {
	cmd   int64
	state string
	owner ownerState
	actor string
}

// nameRowWrite 单个候选核对行的完整写入输入。
type nameRowWrite struct {
	repo    SecretRepo
	d       *ent.HcmPerDocket
	person  *ent.HcmPerPerson
	set     perstore.CandidateSet
	sources []perstore.NameSource
	copies  *nameCopyBatch
	spec    nameRowSpec
}

// writeNameRow 只为本代候选创建核对行，照片状态与独立副本同事务生效。
func (r SecretRepo) writeNameRow(ctx context.Context, tx *ent.Tx, in nameRowWrite) error {
	d, spec := in.d, in.spec
	row, err := tx.HcmPerReview.Create().SetTenantID(d.TenantID).SetBookID(d.BookID).SetRevisionID(d.RevisionID).
		SetMemberID(spec.owner.member).SetBindingID(d.OwnerBindingID).SetActorKey(spec.actor).SetCommandID(spec.cmd).
		SetKind("NAME").SetObjectKey(in.person.PersonNo).SetCandidateID(in.person.ID).SetMatchEpoch(d.MatchEpoch).
		SetSetDigest(in.set.Digest()).SetBasisDigest(d.BasisDigest).SetGeneration(int32(d.MatchEpoch)).SetState(spec.state).Save(ctx)
	if err != nil {
		return err
	}
	// 核对行与候选旧件副本同事务，旧件不跨任务共享。
	photo := reviewPhotoInput{repo: r, d: d, person: in.person, row: row, copies: in.copies, cmd: spec.cmd}
	if err = saveReviewPhoto(ctx, tx, photo); err != nil {
		return err
	}
	return writeNamePools(ctx, tx, row, in.sources)
}

// namePeople 按候选原档号升序取回本批人员，任一缺失整笔拒绝。
func namePeople(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, rows []perstore.Candidate) ([]*ent.HcmPerPerson, error) {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	people, err := tx.HcmPerPerson.Query().Where(p.TenantID(d.TenantID), p.IDIn(ids...)).Order(ent.Asc(p.FieldID)).All(ctx)
	if err != nil || len(people) != len(ids) {
		return nil, roles.ErrConflict
	}
	sort.Slice(people, func(i, j int) bool { return people[i].ID < people[j].ID })
	return people, nil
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
