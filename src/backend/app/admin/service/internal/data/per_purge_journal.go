// 清除事件副本必须位于快照外连续保存，进度不明或回执缺口时不得擦除资料。
package data

import (
	"context"
	"errors"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// ErrPurgePending 表示清除证据或副本未就绪，业务只能显示待处理，不得报成功。
var ErrPurgePending = errors.New("资料清除待处理")

// PurgeJournal 是库外连续事件副本、回执和最新水位的受控接口。
// 正式部署未接入时必须返回错误，调用方按待处理停止清除。
type PurgeJournal interface {
	// Current 返回企业当前可信最新水位；不可用、落后或缺口均返回错误。
	Current(ctx context.Context, tx *ent.Tx, tenant int64) (int64, error)
	// Append 每批复制递增一个连续序号，返回该批回执水位，必须能由 Current 和 Confirm 独立查证。
	Append(ctx context.Context, tx *ent.Tx, event PurgeEvent) (int64, error)
	// Confirm 按水位顺序回读本件本代全部批次。版本为零取所有版，指定阶段或水位时仅取相符批次。
	Confirm(context.Context, *ent.Tx, PurgeReceipt) ([]PurgeEvent, error)
}

// purgeEventValid 限定进入副本的事件只含固定阶段和有效撤用引用。
func purgeEventValid(e PurgeEvent) bool {
	if _, ok := purgeStages[e.Stage]; !ok || e.Key.Tenant <= 0 || e.Key.ID <= 0 || e.Key.UID == "" || e.Key.Item == "" || e.Version <= 0 {
		return false
	}
	for _, v := range e.Revoked {
		if v.Tenant != e.Key.Tenant || v.ID <= 0 || v.Version <= 0 {
			return false
		}
	}
	return true
}

// purgeRecordWith 分批把撤用清单交给连续副本；无副本或任一批失败都保持待处理。
func purgeRecordWith(journal PurgeJournal) func(context.Context, *ent.Tx, PurgeEvent) error {
	return func(ctx context.Context, tx *ent.Tx, event PurgeEvent) error {
		if !purgeEventValid(event) {
			return errSecret
		}
		if journal == nil {
			return ErrPurgePending
		}
		for _, batch := range purgeEventBatches(event) {
			if err := appendPurgeBatch(ctx, tx, journal, batch); err != nil {
				return errors.Join(ErrPurgePending, err)
			}
		}
		return nil
	}
}

// PurgeVerifyRecord 恢复回放只核对外部副本已有事件，不自行追加或覆盖原始进度。
func PurgeVerifyRecord(journal PurgeJournal) func(context.Context, *ent.Tx, PurgeEvent) error {
	return func(ctx context.Context, tx *ent.Tx, event PurgeEvent) error {
		if !purgeEventValid(event) {
			return errSecret
		}
		if journal == nil {
			return ErrPurgePending
		}
		_, err := readBatches(ctx, tx, journal, PurgeReceipt{Key: event.Key, Version: event.Version, Stage: event.Stage})
		return err
	}
}

// purgeEventBatches 按固定大小拆分撤用清单，超过单批不再拒绝整件。
func purgeEventBatches(event PurgeEvent) []PurgeEvent {
	const batchSize = 16
	event.Part, event.Total = 1, max(1, (len(event.Revoked)+batchSize-1)/batchSize)
	if len(event.Revoked) <= batchSize {
		event.Revoked = append([]PurgeUse(nil), event.Revoked...)
		return []PurgeEvent{event}
	}
	out := make([]PurgeEvent, 0, (len(event.Revoked)+batchSize-1)/batchSize)
	for _, batch := range chunkPurgeUses(event.Revoked, batchSize) {
		item := event
		item.Part = len(out) + 1
		item.Revoked = batch
		out = append(out, item)
	}
	return out
}

// chunkPurgeUses 按固定大小切片，避免在事件副本中无限扩大单次载荷。
func chunkPurgeUses(rows []PurgeUse, size int) [][]PurgeUse {
	out := make([][]PurgeUse, 0, (len(rows)+size-1)/size)
	for start := 0; start < len(rows); start += size {
		end := min(start+size, len(rows))
		out = append(out, append([]PurgeUse(nil), rows[start:end]...))
	}
	return out
}

// purgeGuardWith 只有库外水位有效时才把 Verified 标为真；否则按待处理拒绝。
func purgeGuardWith(journal PurgeJournal, allowObjects bool) func(context.Context, *ent.Tx, per.PurgeKey) (per.PurgeScope, error) {
	return func(ctx context.Context, tx *ent.Tx, k per.PurgeKey) (per.PurgeScope, error) {
		scope, err := purgeGuard(ctx, tx, k, allowObjects)
		if err != nil || journal == nil {
			return per.PurgeScope{}, errors.Join(ErrPurgePending, err)
		}
		latest, err := journal.Current(ctx, tx, k.Tenant)
		if err != nil || latest <= 0 {
			return per.PurgeScope{}, errors.Join(ErrPurgePending, err)
		}
		scope.Verified = true
		return scope, nil
	}
}

// appendPurgeBatch 逐批核对连续序号、独立进度和对象回执，任何一项不符都回滚本地事务。
func appendPurgeBatch(ctx context.Context, tx *ent.Tx, journal PurgeJournal, batch PurgeEvent) error {
	before, err := journal.Current(ctx, tx, batch.Key.Tenant)
	if err != nil || before <= 0 {
		return errors.Join(ErrPurgePending, err)
	}
	batch.Through = before + 1
	want := batch.Receipt()
	receipt, err := journal.Append(ctx, tx, batch)
	if err != nil || receipt <= before || receipt != before+1 {
		return errors.Join(ErrPurgePending, err)
	}
	// 写入方声称已接收不能代替独立查询。
	latest, err := journal.Current(ctx, tx, batch.Key.Tenant)
	if err != nil || latest != receipt {
		return errors.Join(ErrPurgePending, err)
	}
	stored, err := journal.Confirm(ctx, tx, want)
	if err != nil || len(stored) != 1 || stored[0].Receipt() != want {
		return ErrPurgePending
	}
	return nil
}
