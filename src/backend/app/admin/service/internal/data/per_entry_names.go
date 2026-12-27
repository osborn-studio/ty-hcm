// 首次办理提交时按已核姓名证件查重并留当前代证据，送审只复核该证据。
package data

import (
	"context"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	ev "go-wind-admin/app/admin/service/internal/data/ent/hcmperevidence"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperperson"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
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
	return entryPair{row: row, kind: form.Originals.Document,
		name: Comparison{Value: reference(nameRow).Freeze(), Scope: namePayloadScope(row, form, "name", "name")},
		id:   Comparison{Value: reference(idRow).Freeze(), Scope: namePayloadScope(row, form, "identity.number", "identity.number")}}, nil
}

// namePayloadScope 共用资料沿用换版登记的使用范围，自有字段按本单原修订登记。
func namePayloadScope(row *ent.HcmPerDocket, form FormContent, field, key string) string {
	if form.Fields[field].Source == "SHARED" {
		return entryUse(row, 0, "shared/"+key).Scope
	}
	return entryUse(row, 0, field).Scope
}

// settleEntryNames 员工提交事务内按当前代重查并写入证据，缺证时保持无证据。
func (w SelfWrite) settleEntryNames(ctx context.Context, tx *ent.Tx) error {
	if w.Store.Keys == nil || w.Command <= 0 {
		return nil
	}
	d, err := w.submittedDocket(ctx, tx)
	if err != nil {
		return err
	}
	// 同代重复提交只留一份证据，并发由事件唯一索引兜底。
	done, err := w.namesRecorded(ctx, tx, d)
	if err != nil || done {
		return err
	}
	q, err := w.Store.EntryIdentifier(ctx, tx, d)
	if err != nil {
		return nil
	}
	m, err := EntryMatches(ctx, tx, q)
	if err != nil || m.State == "CONFLICT" {
		return err
	}
	return w.firstNames(ctx, tx, d, m)
}

// namesRecorded 同代已有证据即复用，避免重复提交追加第二份。
func (w SelfWrite) namesRecorded(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) (bool, error) {
	return tx.HcmPerEvidence.Query().Where(ev.TenantID(d.TenantID), ev.BookID(d.BookID), ev.RevisionID(d.RevisionID),
		ev.EventKey("NAME_SET"), ev.Edition(d.MatchEpoch)).Exist(ctx)
}

// submittedDocket 提交后按当前修订重读同一原单，含刚升代的候选组代次。
func (w SelfWrite) submittedDocket(ctx context.Context, tx *ent.Tx) (*ent.HcmPerDocket, error) {
	s := w.Session
	return tx.HcmPerDocket.Query().Where(d.TenantID(int64(s.Tenant)), d.BookID(s.Book), d.CaseID(s.Case),
		d.RevisionID(w.Target.Revision), d.Kind("ENTRY")).Only(ctx)
}

// firstNames 复用接手的冻结和留证函数，写当前代而不是接手后的新代。
func (w SelfWrite) firstNames(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, m EntryNameMatch) error {
	// 证据记录人取本次本人绑定的真实自然人。
	b, err := tx.HcmPersonBinding.Get(ctx, w.Session.Binding)
	if err != nil {
		return roles.ErrConflict
	}
	// 证据必须与提交命令同事务，不接受后补。
	cmd, err := tx.HcmCommand.Get(ctx, w.Command)
	if err != nil {
		return roles.ErrConflict
	}
	rev, err := tx.HcmRevision.Get(ctx, d.RevisionID)
	if err != nil {
		return roles.ErrConflict
	}
	actor := flow.Actor{MemberID: uint32(w.Session.Member), BindingID: w.Session.Binding, PersonKey: b.PersonKey}
	op := perstore.Takeover{Docket: d, At: w.At, Officer: actor, Next: actor, InProgress: FirstDockets}
	h := perstore.FirstMatch{Outcome: m.State, People: m.People, Source: d.BasisDigest, Version: rev.Version}
	return op.FirstNames(ctx, tx, cmd, h)
}

// EntryMatches 与审批查重共用原件标记和整组锁定，结论仅取当前代。
func EntryMatches(ctx context.Context, tx *ent.Tx, q CandidateQuery) (EntryNameMatch, error) {
	cands, err := LockCandidates(ctx, tx, q)
	if err != nil || len(cands) == 0 {
		return EntryNameMatch{State: "NONE"}, err
	}
	ids, strong, weak := candidateIDs(cands)
	people, err := tx.HcmPerPerson.Query().Where(p.TenantID(q.Tenant), p.IDIn(ids...)).Order(ent.Asc(p.FieldID)).All(ctx)
	if err != nil || len(people) != len(ids) {
		return EntryNameMatch{}, roles.ErrConflict
	}
	state, _ := per.ClassifyMatch(strong, weak)
	return EntryNameMatch{People: people, State: state}, nil
}

// candidateIDs 只按证件强命中区分唯一同一人，其余同名都进入人工核对。
func candidateIDs(cands []perstore.Candidate) ([]int64, []int64, []int64) {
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
	return ids, strong, weak
}

// FirstDockets 首次办理没有既有办理链，保留全部关联登记以免缩小候选门店。
func FirstDockets(rows []*ent.HcmPerDocket) ([]*ent.HcmPerDocket, error) {
	return rows, nil
}
