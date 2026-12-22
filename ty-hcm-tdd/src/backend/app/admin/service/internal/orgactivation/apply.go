// 当前有效版本由原组织树、企业日历和已核准的历史版本共同确定。
package orgactivation

import (
	"context"
	"slices"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmorgversion"
	"go-wind-admin/app/admin/service/internal/orgclock"
	"go-wind-admin/app/admin/service/internal/orgmapping"
	"go-wind-admin/app/admin/service/internal/orgperiod"
)

// Result 返回实际处理的预约数和直接变更及重算路径的组织编号。
type Result struct {
	Applied int      // 已到期并成功领取的版本数
	Changed []uint32 // 审计已覆盖的稳定编号
}

// batch 在一次加锁事务内固定原始生效边界与最新到期修订。
type batch struct {
	Query                                 // 企业及锁后时刻
	ctx     context.Context               // 服务端视图
	tx      *ent.Tx                       // 由调用方提交或回滚
	today   string                        // 核验企业当地日期
	pending []int64                       // 已到期未标记的全部版本
	latest  map[uint32]*ent.HcmOrgVersion // 每个受影响组织的最新核准记录
	view    map[uint32]orgperiod.Node     // 本次核验的企业树
}

// Apply 只在调用者已持有企业授权控制及目录写锁的事务内执行。
func Apply(ctx context.Context, tx *ent.Tx, q Query) (Result, error) {
	if ctx == nil || tx == nil || q.TenantID == 0 || q.Root == 0 {
		return Result{}, ErrConflict
	}
	day, err := orgclock.Day(q.At, q.Zone)
	if err != nil {
		return Result{}, ErrConflict
	}
	b := batch{Query: q, ctx: ctx, tx: tx, today: day, latest: make(map[uint32]*ent.HcmOrgVersion)}
	if err = b.read(); err != nil || len(b.pending) == 0 {
		return Result{}, err
	}
	return b.apply()
}

// apply 重新核对全部到期节点，审核失败时不返回部分结果。
func (b *batch) apply() (Result, error) {
	items, err := b.changes()
	if err != nil {
		return Result{}, err
	}
	if err = b.write(items); err != nil {
		return Result{}, err
	}
	// 对外只返回已应用的真实组织，不返回预约期间的个人依据。
	result := Result{Applied: len(b.pending)}
	for _, item := range items {
		result.Changed = append(result.Changed, item.node.ID)
	}
	slices.Sort(result.Changed)
	return result, nil
}

// read 同时读取历史与未来版本，锁后未到期的申请不触发应用。
func (b *batch) read() error {
	rows, err := b.tx.HcmOrgVersion.Query().Where(hcmorgversion.TenantID(int64(b.TenantID))).
		Order(ent.Asc(hcmorgversion.FieldValidFrom, hcmorgversion.FieldID)).All(b.ctx)
	if err != nil {
		return err
	}
	// 同一组织按已核准生效时刻确定最后一次实际变化。
	versions := make([]orgperiod.Node, 0, len(rows))
	for _, row := range rows {
		n := Node(row)
		if err = b.include(row, n); err != nil {
			return err
		}
		versions = append(versions, n)
	}
	if len(b.pending) == 0 {
		return nil
	}
	// 账套校验覆盖完整时间线，投影仅使用当天唯一生效版本。
	return b.verify(versions)
}

// include 按生效日排序，跨日遗漏仅将最新有效版本应用到 Holo。
func (b *batch) include(row *ent.HcmOrgVersion, n orgperiod.Node) error {
	if row.AppliedAt != nil {
		return nil
	}
	at, err := orgclock.Start(n.From, b.Zone)
	if err != nil || !at.Equal(row.EffectiveAt) {
		return ErrConflict
	}
	if at.After(b.At) {
		return nil
	}
	b.pending = append(b.pending, row.ID)
	b.latest[n.ID] = row
	return nil
}

// verify 始终重新读取本企业的映射和已启用账套。
func (b *batch) verify(rows []orgperiod.Node) error {
	query := orgmapping.Query{TenantID: b.TenantID, Root: b.Root, Zone: b.Zone, At: b.At, Rows: rows}
	if _, err := orgmapping.Verify(b.ctx, b.tx.Client(), query); err != nil {
		return err
	}
	view, err := orgperiod.At(rows, b.Root, b.today)
	if err != nil {
		return ErrConflict
	}
	// 过期历史不能覆盖更新的已应用版本。
	for id, row := range b.latest {
		if view[id].Version != row.ID {
			return ErrConflict
		}
	}
	b.view = view
	if err = b.recheckLinks(); err != nil || b.Verify == nil {
		return err
	}
	return b.checkFacts()
}

// checkFacts 只对本次到期且终态停用的组织复核外部依赖。
func (b *batch) checkFacts() error {
	days := map[uint32]string{}
	for id := range b.latest {
		if n := b.view[id]; n.Status == "OFF" {
			days[id] = n.From
		}
	}
	if len(days) == 0 {
		return nil
	}
	return b.Verify(b.TenantID, days)
}
