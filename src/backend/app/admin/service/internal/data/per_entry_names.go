// 首次办理提交时按已核姓名证件查重并留当前代证据，送审只复核该证据。
package data

import (
	"context"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	rv "go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	pool "go-wind-admin/app/admin/service/internal/data/ent/hcmpertaskpool"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// EntryNameMatch 首次提交时由密封姓名证件得到的整组结论。
type EntryNameMatch struct {
	People []*ent.HcmPerPerson // 直接命中档案
	State  string              // 无候选、唯一同一人或全部候选
}

// EntryIdentifier 只读本人已核的姓名和证件密文，复算受控标记用于查重。
func (r SecretRepo) EntryIdentifier(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket) (CandidateQuery, error) {
	var empty CandidateQuery
	if tx == nil || r.Keys == nil || row == nil {
		return empty, errSecret
	}
	form, err := decodeForm(row)
	if err != nil {
		return empty, errSecret
	}
	rows, pair, err := r.entryPair(ctx, tx, row, form.Content)
	if err != nil {
		return empty, err
	}
	return pair.query(r, rows)
}

// entryPair 复核本人已核的两项密文及用途，不读取其他修订或他人资料。
func (r SecretRepo) entryPair(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket, form FormContent) ([]*ent.HcmPerSecret, entryPair, error) {
	nameRef, idRef := form.Fields["name"].Ref, form.Fields["identity.number"].Ref
	if nameRef <= 0 || idRef <= 0 {
		return nil, entryPair{}, errSecret
	}
	rows, err := r.entryNameRows(ctx, tx, row, form)
	if err != nil {
		return nil, entryPair{}, err
	}
	// 按项名区分姓名和证件，不接受另一项冒充。
	pair, err := namedPair(row, form, rows)
	if err != nil {
		return nil, entryPair{}, err
	}
	return rows, pair, pair.checkUses(ctx, tx, r)
}

// entryNameRows 只锁本单两份仍开放且未清除的密文，缺失即视为未核。
func (r SecretRepo) entryNameRows(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket, form FormContent) ([]*ent.HcmPerSecret, error) {
	// 共用现值可引用本人在其他原单的密文，范围由后续用途登记核对。
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(row.TenantID), s.IDIn(form.Fields["name"].Ref, form.Fields["identity.number"].Ref),
		entrySecrets(row), s.EraseState("OPEN"), s.PurgedAtIsNil(), s.EraseEpoch(0), s.CipherNotNil()).Order(s.ByID()).ForUpdate().All(ctx)
	if err != nil || len(rows) != 2 {
		return nil, errSecret
	}
	return rows, nil
}

// namedPair 按证件种类和用途复算姓名、证件两项引用，不读明文摘要。
func namedPair(row *ent.HcmPerDocket, form FormContent, rows []*ent.HcmPerSecret) (entryPair, error) {
	nameRow, idRow := rows[0], rows[1]
	if nameRow.Item == "ID" {
		nameRow, idRow = idRow, nameRow
	}
	if nameRow.Item != "NAME" || idRow.Item != "ID" {
		return entryPair{}, errSecret
	}
	// 共用现值按只读用途登记，本人新填仍按本修订的对应字段登记。
	nameScope, idScope := entryScopes(row, form)
	return entryPair{row: row, kind: form.Originals.Document,
		name: Comparison{Value: reference(nameRow).Freeze(), Scope: nameScope},
		id:   Comparison{Value: reference(idRow).Freeze(), Scope: idScope}}, nil
}

// entryScopes 四项共用现值有独立用途键，不能按本人新填的用途读取。
func entryScopes(row *ent.HcmPerDocket, form FormContent) (string, string) {
	nameScope, idScope := entryUse(row, 0, "name").Scope, entryUse(row, 0, "identity.number").Scope
	if form.Fields["name"].Source == "SHARED" {
		nameScope = entryUse(row, 0, "shared/name").Scope
	}
	if form.Fields["identity.number"].Source == "SHARED" {
		idScope = entryUse(row, 0, "shared/identity.number").Scope
	}
	return nameScope, idScope
}

// nameSubmit 提交留证所需的本单、经办和命令。
type nameSubmit struct {
	aliases map[string]string // 本次派发和留证共用的企业归并关系
	Docket  *ent.HcmPerDocket // 提交后的当前原单。
	Actor   flow.Actor        // 实际提交经办。
	Command int64             // 本次提交命令。
	At      time.Time         // 提交时刻。
}

// nameKeysReady 仅同企业姓名和证件用途齐备时才可区分无候选与依赖未接入。
func (r SecretRepo) nameKeysReady(d *ent.HcmPerDocket) bool {
	k := r.Keys
	if k == nil || d == nil || k.tenant != d.TenantID {
		return false
	}
	k.mu.RLock()
	defer k.mu.RUnlock()
	return k.active["NAME"] > 0 && k.active["ID"] > 0
}

// SettleNames 提交事务内按当前代查重并留证，本人提交和代录完成共用。
func (r SecretRepo) SettleNames(ctx context.Context, tx *ent.Tx, in nameSubmit) error {
	if tx == nil || in.Command <= 0 || !r.nameKeysReady(in.Docket) {
		return ErrPERDependency
	}
	// 受阻组补上来源后可重派，其余同代重复提交只回读已留证据。
	retry, skip, err := r.settlePlan(ctx, tx, in.Docket)
	if err != nil || skip {
		return err
	}
	// 本人未填姓名或证件时本来就没有可查依据，不能把读取失败也当作无事。
	q, ok, err := r.entryNameQuery(ctx, tx, in.Docket)
	if err != nil || !ok {
		return err
	}
	// 与核对行共用同一批归并关系，留证时才能还原命中旧号的候选族。
	in.aliases, err = tenantAliases(ctx, tx, in.Docket.TenantID)
	if err != nil {
		return err
	}
	if retry {
		return r.retryMatches(ctx, tx, in, q)
	}
	return r.settleMatches(ctx, tx, in, q)
}

// settlePlan 先判断当前组是否受阻可重派，再检查同代证据是否已存在。
func (r SecretRepo) settlePlan(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (bool, bool, error) {
	retry, err := r.blockedNames(ctx, tx, d)
	if err != nil || retry {
		return retry, retry, err
	}
	// 同代重复提交只留一份证据，并发由事件唯一索引兜底。
	done, err := r.namesRecorded(ctx, tx, d)
	return false, done, err
}

// blockedNames 只把当前代全为 BLOCKED 且没有任务池的组视为可重派受阻。
func (r SecretRepo) blockedNames(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (bool, error) {
	rows, err := tx.HcmPerReview.Query().Where(rv.TenantID(d.TenantID), rv.BookID(d.BookID), rv.RevisionID(d.RevisionID),
		rv.Kind("NAME"), rv.MatchEpoch(d.MatchEpoch), rv.StateNEQ("INVALID")).All(ctx)
	if err != nil || len(rows) == 0 {
		return false, err
	}
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		if row.State != "BLOCKED" {
			return false, nil
		}
		ids = append(ids, row.ID)
	}
	open, err := tx.HcmPerTaskPool.Query().Where(pool.ReviewIDIn(ids...), pool.ClosedAtIsNil()).Exist(ctx)
	return !open, err
}

// retryMatches 来源补齐后升组代并重新派发，仍无来源则保持原受阻组。
func (r SecretRepo) retryMatches(ctx context.Context, tx *ent.Tx, in nameSubmit, q CandidateQuery) error {
	m, cands, err := entryMatches(ctx, tx, q)
	if err != nil {
		return err
	}
	hit := nameHit{match: m, cands: cands}
	w, err := r.newDispatch(ctx, tx, in, hit)
	if err != nil || w != nil && len(w.src) == 0 {
		return err
	}
	// 补上来源或候选已变化时先核销旧受阻组，再按新代写入。
	if err = r.expireBlocked(ctx, tx, in); err != nil {
		return err
	}
	next, err := r.bumpEpoch(ctx, tx, in.Docket, in.At)
	if err != nil {
		return err
	}
	in.Docket = next
	return r.resumeRetry(ctx, tx, in, retryState{match: m, hit: hit})
}

// retryState 一次受阻重查得到的判定和整组候选。
type retryState struct {
	match EntryNameMatch // 当前判定
	hit   nameHit        // 当前候选全集
}

// resumeRetry 按新的组代重新冻结摘要、写核对行并留当前代证据。
func (r SecretRepo) resumeRetry(ctx context.Context, tx *ent.Tx, in nameSubmit, st retryState) error {
	if st.match.State == "CONFLICT" {
		return nil
	}
	if st.match.State != "CANDIDATES" || len(st.match.People) == 0 {
		return r.firstNames(ctx, tx, in, st.match)
	}
	// 候选重新以新代冻结，旧候选摘要不能沿用。
	w, err := r.newDispatch(ctx, tx, in, st.hit)
	if err != nil {
		return err
	}
	if err = w.write(); err != nil {
		return err
	}
	return r.firstNames(ctx, tx, in, st.match)
}

// expireBlocked 只核销已挂起的当前代组并关闭遗留池，不删除原记录。
func (r SecretRepo) expireBlocked(ctx context.Context, tx *ent.Tx, in nameSubmit) error {
	d := in.Docket
	ids, err := tx.HcmPerReview.Query().Where(rv.TenantID(d.TenantID), rv.BookID(d.BookID), rv.RevisionID(d.RevisionID),
		rv.Kind("NAME"), rv.MatchEpoch(d.MatchEpoch), rv.StateNEQ("INVALID")).IDs(ctx)
	if err != nil || len(ids) == 0 {
		return err
	}
	if err = invalidateReviews(ctx, tx, perstore.CandidateSet{Tenant: d.TenantID, Book: d.BookID}, ids); err != nil {
		return err
	}
	return tx.HcmPerTaskPool.Update().Where(pool.ReviewIDIn(ids...), pool.ClosedAtIsNil()).
		SetClosedAt(in.At).SetUpdatedAt(in.At).AddVersion(1).Exec(ctx)
}

// bumpEpoch 按当前原单版本升一个组代并返回更新后的快照。
func (r SecretRepo) bumpEpoch(ctx context.Context, tx *ent.Tx, row *ent.HcmPerDocket, at time.Time) (*ent.HcmPerDocket, error) {
	n, err := tx.HcmPerDocket.Update().Where(d.ID(row.ID), d.TenantID(row.TenantID), d.Version(row.Version), d.MatchEpoch(row.MatchEpoch)).
		AddMatchEpoch(1).AddVersion(1).SetUpdatedAt(at).Save(ctx)
	if err != nil {
		return nil, err
	}
	if n != 1 {
		return nil, roles.ErrConflict
	}
	next := *row
	next.MatchEpoch, next.Version = row.MatchEpoch+1, row.Version+1
	return &next, nil
}

// settleMatches 候选在同事务派发，冲突只留证据不派任务。
func (r SecretRepo) settleMatches(ctx context.Context, tx *ent.Tx, in nameSubmit, q CandidateQuery) error {
	m, cands, err := entryMatches(ctx, tx, q)
	if err != nil {
		return err
	}
	if err = r.dispatchNames(ctx, tx, in, nameHit{match: m, cands: cands}); err != nil {
		return err
	}
	if m.State == "CONFLICT" {
		return nil
	}
	return r.firstNames(ctx, tx, in, m)
}

// entryNameQuery 只领取姓名和证件都已填的原单，其余合法跳过。
func (r SecretRepo) entryNameQuery(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (CandidateQuery, bool, error) {
	form, err := decodeForm(d)
	if err != nil {
		return CandidateQuery{}, false, err
	}
	if form.Content.Fields["name"].Ref <= 0 || form.Content.Fields["identity.number"].Ref <= 0 {
		return CandidateQuery{}, false, nil
	}
	q, err := r.EntryIdentifier(ctx, tx, d)
	return q, err == nil, err
}

// namesRecorded 同代已有证据即复用，避免重复提交追加第二份。
func (r SecretRepo) namesRecorded(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (bool, error) {
	return tx.HcmPerEvidence.Query().Where(ev.TenantID(d.TenantID), ev.BookID(d.BookID), ev.RevisionID(d.RevisionID),
		ev.EventKey("NAME_SET"), ev.Edition(d.MatchEpoch)).Exist(ctx)
}

// firstNames 复用接手的冻结和留证函数，写当前代而不是接手后的新代。
func (r SecretRepo) firstNames(ctx context.Context, tx *ent.Tx, in nameSubmit, m EntryNameMatch) error {
	// 证据必须与提交命令同事务，不接受后补。
	cmd, err := tx.HcmCommand.Get(ctx, in.Command)
	if err != nil {
		return roles.ErrConflict
	}
	rev, err := tx.HcmRevision.Get(ctx, in.Docket.RevisionID)
	if err != nil {
		return roles.ErrConflict
	}
	op := perstore.Takeover{Docket: in.Docket, Aliases: in.aliases, At: in.At, Officer: in.Actor, Next: in.Actor, InProgress: FirstDockets}
	h := perstore.FirstMatch{Outcome: m.State, People: m.People, Source: in.Docket.BasisDigest, Version: rev.Version}
	return op.FirstNames(ctx, tx, cmd, h)
}

// settleEntryNames 本人提交后重读本单并补当前经办身份，再走共用留证。
func (w SelfWrite) settleEntryNames(ctx context.Context, tx *ent.Tx) error {
	if tx == nil || w.Store.Keys == nil || w.Command <= 0 {
		return ErrPERDependency
	}
	d, err := w.submittedDocket(ctx, tx)
	if err != nil {
		return err
	}
	b, err := tx.HcmPersonBinding.Get(ctx, w.Session.Binding)
	if err != nil {
		return roles.ErrConflict
	}
	actor := flow.Actor{MemberID: uint32(w.Session.Member), BindingID: w.Session.Binding, PersonKey: b.PersonKey}
	return w.Store.SettleNames(ctx, tx, nameSubmit{Docket: d, Actor: actor, Command: w.Command, At: w.At})
}

// submittedDocket 提交后按当前修订重读同一原单，含刚升代的候选组代次。
func (w SelfWrite) submittedDocket(ctx context.Context, tx *ent.Tx) (*ent.HcmPerDocket, error) {
	s := w.Session
	return tx.HcmPerDocket.Query().Where(d.TenantID(int64(s.Tenant)), d.BookID(s.Book), d.CaseID(s.Case),
		d.RevisionID(w.Target.Revision), d.Kind("ENTRY")).Only(ctx)
}

// EntryMatches 与审批查重共用原件标记和整组锁定，结论仅取当前代。
func EntryMatches(ctx context.Context, tx *ent.Tx, q CandidateQuery) (EntryNameMatch, error) {
	m, _, err := entryMatches(ctx, tx, q)
	return m, err
}

// EntryNameMatchFor 自填和手工来源按已密封的姓名证件重查，未密封或未填两项时返回 false。
func (r SecretRepo) EntryNameMatchFor(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (EntryNameMatch, bool, error) {
	if tx == nil || !r.nameKeysReady(d) {
		return EntryNameMatch{}, false, ErrPERDependency
	}
	// 只读取已密封且姓名、证件两项齐全的原单。
	form, err := decodeForm(d)
	if err != nil {
		return EntryNameMatch{}, false, nil
	}
	if form.Content.Fields["name"].Ref <= 0 || form.Content.Fields["identity.number"].Ref <= 0 {
		return EntryNameMatch{}, false, nil
	}
	// 有密封依据时读取失败必须上抛，不能当作没有同名。
	q, err := r.EntryIdentifier(ctx, tx, d)
	if err != nil {
		return EntryNameMatch{}, true, err
	}
	// 同一次判定与审批查重共用锁定结果。
	m, err := EntryMatches(ctx, tx, q)
	return m, true, err
}

// entryMatches 同一次锁定同时给出结论和候选全集，派发不再查第二遍。
func entryMatches(ctx context.Context, tx *ent.Tx, q CandidateQuery) (EntryNameMatch, []perstore.Candidate, error) {
	cands, err := LockCandidates(ctx, tx, q)
	if err != nil || len(cands) == 0 {
		return EntryNameMatch{State: "NONE"}, cands, err
	}
	ids, state := classifiedNames(cands)
	people, err := tx.HcmPerPerson.Query().Where(p.TenantID(q.Tenant), p.IDIn(ids...)).Order(ent.Asc(p.FieldID)).All(ctx)
	if err != nil || len(people) != len(ids) {
		return EntryNameMatch{}, nil, roles.ErrConflict
	}
	return EntryNameMatch{People: people, State: state}, cands, nil
}

// NameOutcome 刷新和首派均按原档命中、现根归属区分唯一、冲突和待核组。
func NameOutcome(rows []perstore.Candidate) string {
	_, outcome := classifiedNames(rows)
	return outcome
}

// classifiedNames 同根多个原号可唯一认领，跨根强弱冲突不得派同名。
func classifiedNames(cands []perstore.Candidate) ([]int64, string) {
	ids := make([]int64, 0, len(cands))
	var strong, weak []int64
	for _, c := range cands {
		ids = append(ids, c.ID)
		if c.Strong {
			strong = append(strong, c.ID)
		} else {
			weak = append(weak, c.ID)
		}
	}
	state, _ := per.ClassifyMatch(strong, weak)
	return ids, state
}

// FirstDockets 首次办理没有既有办理链，保留全部关联登记以免缩小候选门店。
func FirstDockets(rows []*ent.HcmPerDocket) ([]*ent.HcmPerDocket, error) {
	return rows, nil
}

// FreezeUnassigned 无候选或唯一命中时重留当前代证据，绝不建立人工核对行。
func (r SecretRepo) FreezeUnassigned(ctx context.Context, tx *ent.Tx, in NameReviewWrite) error {
	d := in.Docket
	if !r.nameKeysReady(d) || in.Cmd <= 0 || in.Set.Epoch != d.MatchEpoch {
		return ErrPERDependency
	}
	actor, err := tx.HcmPersonBinding.Get(ctx, d.OwnerBindingID)
	if err != nil {
		return err
	}
	// 使用全企业归并链与首派同源，候选清单仅取本代已核准的原号。
	aliases, err := tenantAliases(ctx, tx, d.TenantID)
	if err != nil {
		return err
	}
	who := flow.Actor{MemberID: uint32(d.OwnerMember), BindingID: d.OwnerBindingID, PersonKey: actor.PersonKey}
	submit := nameSubmit{Docket: d, Command: in.Cmd, Actor: who, At: in.At, aliases: aliases}
	return r.freezeOutcome(ctx, tx, submit, in.Set.Rows)
}

// freezeOutcome 只有可信唯一命中才读取现行档案，空组直接留证。
func (r SecretRepo) freezeOutcome(ctx context.Context, tx *ent.Tx, submit nameSubmit, rows []perstore.Candidate) error {
	m := EntryNameMatch{State: NameOutcome(rows)}
	var err error
	if m.State == "UNIQUE" {
		m.People, err = namePeople(ctx, tx, submit.Docket, rows)
		if err != nil {
			return err
		}
	} else if m.State != "NONE" {
		return roles.ErrConflict
	}
	return r.firstNames(ctx, tx, submit, m)
}
