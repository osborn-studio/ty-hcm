// 逐处核对一件资料的十二个去向。结论只来自锁内的库内事实，拿不准就按待处理停下。
package data

import (
	"context"
	"fmt"
	"log"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
)

// 每处核对的三种放行结论。
const (
	locateAbsent      = "ABSENT"      // 没有
	locateCleared     = "CLEARED"     // 有过，已清除
	locateIndependent = "INDEPENDENT" // 有，各自按自己的期限清除
)

// locateScope 与本件有关的人、单据、工作和其他密文。
type locateScope struct {
	tx       *ent.Tx             // 持有企业锁和原行锁的事务
	tenant   int64               // 企业
	row      *ent.HcmPerSecret   // 本件，含密文
	tokens   [][]byte            // 本件中的号码，用完清零
	subjects []string            // 人员键
	people   []int64             // 人员档案
	cases    []int64             // 原单
	jobs     []int64             // 工作
	batches  []int64             // 批次
	kin      []*ent.HcmPerSecret // 同一人或同一原单的其他密文
	dated    map[int64]bool      // 有自己期限的密文
}

// locateStep 一处去向和它的核对方法。
type locateStep struct {
	at  per.PurgeLocation                     // 去向
	run func(context.Context) (string, error) // 核对方法
}

// Inspect 每处给出一条结论。任何一处拿不准都不返回结论。
func (g *PurgeLedger) Inspect(ctx context.Context, tx *ent.Tx, q per.PurgeSubject) ([]per.PurgeFinding, error) {
	t, err := g.turn(ctx, tx, q.Key.Tenant)
	if err != nil {
		return nil, err
	}
	row, err := locateRow(ctx, tx, q)
	if err != nil {
		return nil, ErrPurgePending
	}
	backup := fmt.Sprintf("ledger/%s/%d", t.Mark(), t.Water())
	// 已清除的原件只凭原回执说明，不再查找已经没有的内容。
	if row.EraseState == "PURGED" {
		return clearedFindings(q, backup), nil
	}
	scope := &locateScope{tx: tx, tenant: q.Key.Tenant, row: row}
	defer scope.wipe()
	found, err := scope.findings(ctx, g.keys, q)
	if err != nil {
		return nil, err
	}
	return append(found, per.PurgeFinding{Subject: q, Location: per.OriginalSecret, Result: "ORIGINAL", Proof: "locked-row"},
		per.PurgeFinding{Subject: q, Location: per.RecoveryCopy, Result: locateIndependent, Proof: backup}), nil
}

// locateRow 编号、随机号、代次和版本都相符才算同一件。
func locateRow(ctx context.Context, tx *ent.Tx, q per.PurgeSubject) (*ent.HcmPerSecret, error) {
	k := q.Key
	return tx.HcmPerSecret.Query().Where(s.TenantID(k.Tenant), s.ID(k.ID), s.UID(k.UID), s.Item(k.Item), s.EraseEpoch(k.Epoch), s.Version(q.Version)).Only(ctx)
}

// clearedFindings 清除时已逐处核对过，恢复副本仍由记录文件负责。
func clearedFindings(q per.PurgeSubject, proof string) []per.PurgeFinding {
	var out []per.PurgeFinding
	for bit := per.OriginalSecret; bit <= per.RecoveryCopy; bit <<= 1 {
		result := locateCleared
		if bit == per.RecoveryCopy {
			result = locateIndependent
		}
		out = append(out, per.PurgeFinding{Subject: q, Location: bit, Result: result, Proof: proof})
	}
	return out
}

// findings 先备齐号码和关联范围，再逐处核对。失败时只记编号和位置。
func (v *locateScope) findings(ctx context.Context, keys *PersonnelKeys, q per.PurgeSubject) ([]per.PurgeFinding, error) {
	if err := v.load(ctx, keys); err != nil {
		return nil, v.blocked(per.OriginalSecret)
	}
	var out []per.PurgeFinding
	for _, step := range v.steps() {
		result, err := step.run(ctx)
		if err != nil {
			return nil, v.blocked(step.at)
		}
		out = append(out, per.PurgeFinding{Subject: q, Location: step.at, Result: result, Proof: fmt.Sprintf("locate/%d/%d", v.row.ID, step.at)})
	}
	return out, nil
}

// blocked 人工据此知道是哪一件、哪一处没有放行。
func (v *locateScope) blocked(at per.PurgeLocation) error {
	log.Printf("PER_PURGE_LOCATE_BLOCKED tenant=%d secret=%d location=%d", v.tenant, v.row.ID, at)
	return ErrPurgePending
}

// steps 除原件和备份外的十处。
func (v *locateScope) steps() []locateStep {
	return []locateStep{
		{per.WorkingDraft, v.drafts},
		{per.ApprovalSnapshot, v.snapshots},
		{per.StaffRoster, v.roster},
		{per.SearchCache, v.search},
		{per.PhotoReading, v.readings},
		{per.TemporaryUpload, v.uploads},
		{per.ImportExport, v.transfers},
		{per.FileAttachment, v.attachments},
		{per.RestrictedNote, v.notes},
		{per.AuthorizedCopy, v.copies},
	}
}

// load 号码验读失败时不能判断其他地方有没有同一号码，整件停下。
func (v *locateScope) load(ctx context.Context, keys *PersonnelKeys) error {
	if err := v.readTokens(keys); err != nil {
		return err
	}
	if err := v.loadUses(ctx); err != nil {
		return err
	}
	if err := v.loadDockets(ctx); err != nil {
		return err
	}
	return v.loadKin(ctx)
}

// loadUses 本件全部用途给出人员、原单和工作。
func (v *locateScope) loadUses(ctx context.Context) error {
	rows, err := v.tx.HcmPerRetention.Query().Where(u.TenantID(v.tenant), u.SecretID(v.row.ID)).All(ctx)
	if err != nil || len(rows) == 0 {
		return errSecretFault
	}
	for _, row := range rows {
		v.subjects = appendValue(v.subjects, row.SubjectKey)
		v.cases = appendValue(v.cases, row.CaseID)
		v.jobs = appendValue(v.jobs, row.EmploymentID)
	}
	// 原件自身登记的归属也要计入。
	v.people = appendValue(v.people, v.row.PersonID)
	v.cases = appendValue(v.cases, v.row.CaseID)
	v.batches = appendValue(v.batches, v.row.BatchID)
	return nil
}

// appendValue 空值和重复值不计入。
func appendValue[T comparable](list []T, value *T) []T {
	if value == nil || slices.Contains(list, *value) {
		return list
	}
	return append(list, *value)
}

// loadDockets 同一人的其他单据也可能带有同一号码。
func (v *locateScope) loadDockets(ctx context.Context) error {
	rows, err := v.tx.HcmPerDocket.Query().Where(d.TenantID(v.tenant), d.Or(d.CaseIDIn(v.cases...), d.SubjectKeyIn(v.subjects...),
		d.PersonIDIn(v.people...), d.EmploymentIDIn(v.jobs...))).Select(d.FieldCaseID, d.FieldPersonID, d.FieldEmploymentID).All(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		v.cases = appendValue(v.cases, &row.CaseID)
		v.people = appendValue(v.people, row.PersonID)
		v.jobs = appendValue(v.jobs, row.EmploymentID)
	}
	return nil
}

// loadKin 找出同一人或同一原单的其他密文，再核对每件是否有自己的期限。
func (v *locateScope) loadKin(ctx context.Context) error {
	uses, err := v.tx.HcmPerRetention.Query().Where(u.TenantID(v.tenant), u.Or(u.SubjectKeyIn(v.subjects...), u.CaseIDIn(v.cases...),
		u.EmploymentIDIn(v.jobs...))).Select(u.FieldSecretID).All(ctx)
	if err != nil {
		return err
	}
	ids := make([]int64, 0, len(uses))
	for _, row := range uses {
		ids = append(ids, row.SecretID)
	}
	// 没有用途行的密文只能从归属找到。
	v.kin, err = v.tx.HcmPerSecret.Query().Where(s.TenantID(v.tenant), s.IDNEQ(v.row.ID), s.Or(s.IDIn(ids...), s.CaseIDIn(v.cases...), s.PersonIDIn(v.people...))).
		Select(s.FieldID, s.FieldItem, s.FieldEraseState).All(ctx)
	if err != nil {
		return err
	}
	return v.loadDated(ctx)
}

// loadDated 一次查出哪些密文有用途行。有用途行的会按自己的期限另行清除。
func (v *locateScope) loadDated(ctx context.Context) error {
	ids := make([]int64, 0, len(v.kin))
	for _, row := range v.kin {
		ids = append(ids, row.ID)
	}
	rows, err := v.tx.HcmPerRetention.Query().Where(u.TenantID(v.tenant), u.SecretIDIn(ids...)).Select(u.FieldSecretID).All(ctx)
	if err != nil {
		return err
	}
	// 只记有无，不看期限长短，期限由清除流程另行判断。
	v.dated = make(map[int64]bool, len(rows))
	for _, row := range rows {
		v.dated[row.SecretID] = true
	}
	return nil
}

// wipe 号码只在本次核对期间留在内存。
func (v *locateScope) wipe() {
	for _, token := range v.tokens {
		clear(token)
	}
}
