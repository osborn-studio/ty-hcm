// 记录与数据库逐件对照。只看编号、状态和版本，对不上就停下，不推测。
package data

import (
	"context"
	"slices"

	"entgo.io/ent/dialect/sql"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperarchivemap"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/purgelog"
)

// ledgerChunk 单次查询的编号上限，低于数据库参数上限。
const ledgerChunk = 5000

// ledgerState 一条事件在当前数据库里的体现程度。
type ledgerState uint8

const (
	ledgerOdd    ledgerState = iota // 对不上，不能推断
	ledgerDone                      // 已经体现
	ledgerBefore                    // 恰好停在前一版
	ledgerOlder                     // 比前一版更早
	ledgerGone                      // 库里没有这份资料
)

// ledgerFacts 记录涉及的资料行和用途行。
type ledgerFacts struct {
	rows map[int64]*ent.HcmPerSecret    // 资料
	uses map[int64]*ent.HcmPerRetention // 被撤回的用途
}

// loadLedgerFacts 按编号整批读取，不加载密文。零代撤回只能从用途行看出是否生效。
func loadLedgerFacts(ctx context.Context, tx *ent.Tx, tenant int64, events []purgelog.Event) (ledgerFacts, error) {
	f := ledgerFacts{rows: map[int64]*ent.HcmPerSecret{}, uses: map[int64]*ent.HcmPerRetention{}}
	ids, uses := ledgerIDs(events)
	for part := range slices.Chunk(ids, ledgerChunk) {
		if err := f.addRows(ctx, tx, tenant, part); err != nil {
			return f, err
		}
	}
	// 用途行另行分批，两类编号互不相干。
	for part := range slices.Chunk(uses, ledgerChunk) {
		if err := f.addUses(ctx, tx, tenant, part); err != nil {
			return f, err
		}
	}
	return f, nil
}

// addRows 读取一批资料行。
func (f ledgerFacts) addRows(ctx context.Context, tx *ent.Tx, tenant int64, ids []int64) error {
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(tenant), s.IDIn(ids...)).
		Select(s.FieldID, s.FieldUID, s.FieldVersion, s.FieldEraseState, s.FieldEraseEpoch).All(ctx)
	if err != nil {
		return errSecretFault
	}
	for _, row := range rows {
		f.rows[row.ID] = row
	}
	return nil
}

// addUses 读取一批用途行。
func (f ledgerFacts) addUses(ctx context.Context, tx *ent.Tx, tenant int64, ids []int64) error {
	rows, err := tx.HcmPerRetention.Query().Where(u.TenantID(tenant), u.IDIn(ids...)).
		Select(u.FieldID, u.FieldSecretID, u.FieldVersion, u.FieldState).All(ctx)
	if err != nil {
		return errSecretFault
	}
	for _, row := range rows {
		f.uses[row.ID] = row
	}
	return nil
}

// ledgerIDs 收集去重后的资料和零代撤回用途。
func ledgerIDs(events []purgelog.Event) ([]int64, []int64) {
	var ids, uses []int64
	for _, e := range events {
		ids = append(ids, e.ID)
		// 封底及以后的结果看资料行即可。
		if e.Epoch > 0 {
			continue
		}
		for _, use := range e.Revoked {
			uses = append(uses, use.ID)
		}
	}
	slices.Sort(ids)
	slices.Sort(uses)
	return slices.Compact(ids), slices.Compact(uses)
}

// state 编号可能在恢复后被重新使用，随机号不同就是另一份资料。
func (f ledgerFacts) state(e purgelog.Event) ledgerState {
	row := f.rows[e.ID]
	if row == nil || row.UID != e.UID {
		return ledgerGone
	}
	if e.Epoch == 0 {
		return f.useState(e)
	}
	return rowLedgerState(row, e)
}

// rowLedgerState 按代次和版本判断资料行停在事件之前还是之后。
func rowLedgerState(row *ent.HcmPerSecret, e purgelog.Event) ledgerState {
	if row.EraseEpoch == e.Epoch && (row.Version > e.Version || row.Version == e.Version && row.EraseState == ledgerRowState(e.Stage)) {
		return ledgerDone
	}
	// 封底会使代次加一，其余阶段代次不变。
	prior := e.Epoch
	if e.Stage == "SEALED" {
		prior--
	}
	if row.EraseEpoch == prior && row.Version == e.Version-1 {
		return ledgerBefore
	}
	// 代次或版本更低都说明库比记录旧。
	if row.EraseEpoch < e.Epoch || row.EraseEpoch == e.Epoch && row.Version < e.Version {
		return ledgerOlder
	}
	return ledgerOdd
}

// ledgerRowState 拒绝投递后资料行回到已封闭。
func ledgerRowState(stage string) string {
	if stage == "REFUSED" {
		return "SEALED"
	}
	return stage
}

// useState 同一条事件撤回的用途必须同时生效或同时没生效。
func (f ledgerFacts) useState(e purgelog.Event) ledgerState {
	seen := map[ledgerState]bool{}
	// 逐个用途取得结论，再看是否一致。
	for _, use := range e.Revoked {
		row := f.uses[use.ID]
		switch {
		case row == nil || row.SecretID != e.ID:
			seen[ledgerOlder] = true
		case row.State == "CLOSED" && row.Version > use.Version:
			seen[ledgerDone] = true
		case row.State == "OPEN" && row.Version == use.Version:
			seen[ledgerBefore] = true
		case row.State == "OPEN" && row.Version < use.Version:
			seen[ledgerOlder] = true
		// 版本更高却仍开放，说明行被改过。
		default:
			return ledgerOdd
		}
	}
	return soleState(seen)
}

// soleState 没有用途或结论混杂都算对不上。都未生效时按较早的一种处理。
func soleState(seen map[ledgerState]bool) ledgerState {
	if len(seen) == 0 || seen[ledgerDone] && len(seen) > 1 {
		return ledgerOdd
	}
	for _, v := range []ledgerState{ledgerDone, ledgerOlder, ledgerBefore} {
		if seen[v] {
			return v
		}
	}
	return ledgerOdd
}

// settle 上次中断留下的未定事件按库内事实补结论。它们来自同一事务，结论必须一致。
func (g *PurgeLedger) settle(ctx context.Context, tx *ent.Tx, t *ledgerTurn) error {
	rows := t.Pending()
	if len(rows) == 0 {
		return nil
	}
	f, err := loadLedgerFacts(ctx, tx, t.tenant, rows)
	if err != nil {
		return err
	}
	done, err := g.effective(f, rows)
	if err != nil {
		return err
	}
	// 一部分生效、一部分没生效，说明库或记录被改过。
	switch done {
	case len(rows):
		return t.Keep()
	case 0:
		return t.Void()
	}
	return errLedgerPending
}

// effective 数出已经生效的事件，任何一条说不清就停下。
func (g *PurgeLedger) effective(f ledgerFacts, rows []purgelog.Event) (int, error) {
	done := 0
	for _, e := range rows {
		ok, known := g.verdict(f.state(e), e.Stage)
		if !known {
			return 0, errLedgerPending
		}
		if ok {
			done++
		}
	}
	return done, nil
}

// verdict 日常只认两种确定情形。恢复旧库后看不到提交证据，已到清除一步的按已清除处理。
func (g *PurgeLedger) verdict(state ledgerState, stage string) (bool, bool) {
	if state == ledgerDone || state == ledgerBefore && !g.restored {
		return state == ledgerDone, true
	}
	if !g.restored || state == ledgerOdd {
		return false, false
	}
	return stage == "PURGED", true
}

// consistent 库内登记、清除痕迹和记录须互相对得上。日常使用时库不能比记录旧。
func (g *PurgeLedger) consistent(ctx context.Context, tx *ent.Tx, t *ledgerTurn) error {
	mark, err := ledgerMark(ctx, tx, t.tenant)
	if err != nil {
		return err
	}
	if mark == "" && !g.restored {
		return errLedgerUnregistered
	}
	if mark != "" && mark != t.Mark() {
		return errLedgerOther
	}
	// 恢复模式只要求库里的清除痕迹都有记录，日常还要求记录里的事件库里都有。
	if err = ledgerCovers(ctx, tx, t.tenant, t.Active()); err != nil || g.restored {
		return err
	}
	return ledgerReflected(ctx, tx, t)
}

// ledgerReflected 记录里的事件在库里都要看得到。
func ledgerReflected(ctx context.Context, tx *ent.Tx, t *ledgerTurn) error {
	events := t.Active()
	f, err := loadLedgerFacts(ctx, tx, t.tenant, events)
	if err != nil {
		return err
	}
	for _, e := range events {
		if state := f.state(e); state != ledgerDone && state != ledgerGone {
			return errLedgerStale
		}
	}
	return nil
}

// ledgerPoint 资料行停留的确切位置。
type ledgerPoint struct {
	id      int64  // 资料
	uid     string // 随机号
	epoch   int32  // 代次
	version int64  // 行版
	state   string // 状态
}

// ledgerCovers 库里每份进过清除流程的资料，都要在记录里找到同版事件。
func ledgerCovers(ctx context.Context, tx *ent.Tx, tenant int64, events []purgelog.Event) error {
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(tenant), s.EraseEpochGT(0), notArchived(s.FieldID)).
		Select(s.FieldID, s.FieldUID, s.FieldVersion, s.FieldEraseState, s.FieldEraseEpoch).All(ctx)
	if err != nil {
		return errSecretFault
	}
	seen := make(map[ledgerPoint]bool, len(events))
	for _, e := range events {
		seen[ledgerPoint{e.ID, e.UID, e.Epoch, e.Version, ledgerRowState(e.Stage)}] = true
	}
	// 少一件都说明记录不完整。
	for _, row := range rows {
		if !seen[ledgerPoint{row.ID, row.UID, row.EraseEpoch, row.Version, row.EraseState}] {
			return errLedgerMissing
		}
	}
	return nil
}

// notArchived 排除旧系统迁出件，它们创建时就已封闭，不走本清除流程。
func notArchived(field string) func(*sql.Selector) {
	return func(q *sql.Selector) {
		m := sql.Table(a.Table)
		legacy := sql.Select(m.C(a.FieldID)).From(m).Where(sql.And(
			sql.ColumnsEQ(m.C(a.FieldTenantID), q.C(s.FieldTenantID)),
			sql.ColumnsEQ(m.C(a.FieldSecretID), q.C(field)),
			sql.In(m.C(a.FieldObjectKind), "FILE", "ARTIFACT")))
		q.Where(sql.NotExists(legacy))
	}
}
