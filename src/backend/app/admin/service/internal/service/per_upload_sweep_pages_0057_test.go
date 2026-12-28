// 临时分块按页续扫，失败回执与迟到写均须在回绕时再次核对。
package service

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperpart"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// sweepFixture57 登记清理指令并使用真实的 24 小时边界。
func sweepFixture57(t *testing.T) (*dueFixture56, int64, string) {
	t.Helper()
	f := dueFacts56(t)
	f.write56(t)
	f.seedSweep56()
	first, key := f.stagedSweep56(t)
	f.db.HcmPerUpload.UpdateOne(first).SetFirstAt(purgeDueAt.Add(-24 * time.Hour)).SetDeadline(purgeDueAt).ExecX(f.ctx)
	return f, first.ID, key
}

// extendSweep57 在首尾两份真实分块间插入已封闭的无分块断点，模拟历史前缀积累。
func (f *dueFixture56) extendSweep57(t *testing.T, first, last int64) string {
	t.Helper()
	var rows []*ent.HcmPerUploadCreate
	for id := first + 1; id <= last; id++ {
		rows = append(rows, f.db.HcmPerUpload.Create().SetID(id).SetTenantID(1).SetBookID(2).
			SetMemberID(7).SetBindingID(9).SetActorKey("synthetic").SetCommandID(f.cmd).
			SetRootID(id).SetAttempt(1).SetTargetKey("photo").SetFirstAt(purgeDueLast).
			SetDeadline(purgeDueLast.Add(24*time.Hour)).SetExpectedDigest(digest56("photo")).SetState("EXPIRED"))
	}
	f.db.HcmPerUpload.CreateBulk(rows...).ExecX(f.ctx)
	// 尾件若未真正清理，不能用翻页次数代替物理回查。
	area := perstore.PartArea{Tenant: 1, Upload: last}
	key := area.NewKey()
	require.NoError(t, area.Put(key, []byte("synthetic-part")))
	f.db.HcmPerPart.Create().SetTenantID(1).SetBookID(2).SetUploadID(last).SetOrdinal(1).SetObjectKey(key).
		SetDigest(digest56("part")).SetSizeBytes(14).SetState("CLOSED").ExecX(f.ctx)
	return key
}

// TestPER0057SweepResume 第六页下轮可达，扫尾后还要回查第一页迟到的孤件。
func TestPER0057SweepResume(t *testing.T) {
	f, first, key := sweepFixture57(t)
	last := first + 500
	tail := f.extendSweep57(t, first, last)
	done, err := RunDueUploadSweeps(f.ctx, f.db, f.keys, purgeDueAt)
	require.NoError(t, err)
	require.Equal(t, 5, done)
	f.assertSwept57(t, first, key)
	require.Equal(t, "CLOSED", f.part57(last).State)
	// 清过的前缀仍需轮转，不能永久过滤。
	area := perstore.PartArea{Tenant: 1, Upload: first}
	require.NoError(t, area.Put(key, []byte("synthetic-late")))
	require.NoError(t, sweepOnce57(f))
	f.assertSwept57(t, last, tail)
	require.NoError(t, sweepOnce57(f))
	f.assertSwept57(t, first, key)
}

// part57 按上传定位唯一合成分块。
func (f *dueFixture56) part57(id int64) *ent.HcmPerPart {
	return f.db.HcmPerPart.Query().Where(hcmperpart.UploadID(id)).OnlyX(f.ctx)
}

// TestPER0057SweepFailedPage 回填失败不报成功，也不能让第二页等待失败恢复。
func TestPER0057SweepFailedPage(t *testing.T) {
	f, first, key := sweepFixture57(t)
	last := first + 100
	tail := f.extendSweep57(t, first, last)
	failFirstReceipt57(f.db)
	done, err := RunDueUploadSweeps(f.ctx, f.db, f.keys, purgeDueAt)
	require.Error(t, err)
	require.Equal(t, "CLOSED", f.part57(first).State)
	_, read := (perstore.PartArea{Tenant: 1, Upload: first}).Sealed(key)
	require.ErrorIs(t, read, fs.ErrNotExist)
	// 失败页不计进度，下一页独立回填。
	require.Equal(t, 1, done)
	f.assertSwept57(t, last, tail)
	version := f.partVersion57(last)
	require.NoError(t, sweepOnce57(f))
	f.assertSwept57(t, first, key)
	require.Equal(t, version, f.partVersion57(last))
}

// failFirstReceipt57 只让第一批删除后的独立回填事务失败一次。
func failFirstReceipt57(db *ent.Client) {
	failed := false
	db.HcmPerPart.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if state, ok := m.Field("state"); ok && state == "PURGED" && !failed {
				failed = true
				return nil, errors.New("合成回填失败")
			}
			return next.Mutate(ctx, m)
		})
	})
}

// TestPER0057SweepAttached 归单立即撤销临时件，正式原件、密文和原用途都不能随之撤销。
func TestPER0057SweepAttached(t *testing.T) {
	f, id, key := sweepFixture57(t)
	asset := f.db.HcmPerAsset.Query().OnlyX(f.ctx)
	before := f.row56()
	use := f.db.HcmPerRetention.Query().OnlyX(f.ctx)
	f.db.HcmPerUpload.UpdateOneID(id).SetState("ATTACHED").SetAssetID(asset.ID).
		SetFirstAt(purgeDueAt).SetDeadline(purgeDueAt.Add(24 * time.Hour)).ExecX(f.ctx)
	upload := f.db.HcmPerUpload.GetX(f.ctx, id)
	f.db.HcmPerPart.UpdateOne(f.part57(id)).SetState("CLOSED").ExecX(f.ctx)
	require.NoError(t, sweepOnce57(f))
	// 实际删除分块，已归单回执和独立的正式件保持原版。
	require.Equal(t, "PURGED", f.part57(id).State)
	_, err := os.Lstat(filepath.Join(os.Getenv("PLAT_PER_MATERIAL_DIR"), key))
	require.ErrorIs(t, err, fs.ErrNotExist)
	require.EqualExportedValues(t, upload, f.db.HcmPerUpload.GetX(f.ctx, id))
	require.EqualExportedValues(t, asset, f.db.HcmPerAsset.GetX(f.ctx, asset.ID))
	require.EqualExportedValues(t, before, f.row56())
	require.EqualExportedValues(t, use, f.db.HcmPerRetention.GetX(f.ctx, use.ID))
}

// TestPER0057SweepBlockedPrefix 单个无法删除的临时对象不能阻塞其后的健康前缀。
func TestPER0057SweepBlockedPrefix(t *testing.T) {
	f, first, key := sweepFixture57(t)
	tail := f.extendSweep57(t, first, first+1)
	block := blockPrefix57(t, key)
	_, err := RunDueUploadSweeps(f.ctx, f.db, f.keys, purgeDueAt)
	require.Error(t, err)
	require.Equal(t, "CLOSED", f.part57(first).State)
	f.assertSwept57(t, first+1, tail)
	// 障碍消除后回绕，失败件也能独立完成。
	require.NoError(t, os.Remove(block))
	require.NoError(t, sweepOnce57(f))
	f.assertSwept57(t, first, key)
}

// blockPrefix57 用非空目录模拟外部删除失败，权限不同的测试进程均可复现。
func blockPrefix57(t *testing.T, key string) string {
	t.Helper()
	path := filepath.Join(os.Getenv("PLAT_PER_MATERIAL_DIR"), key)
	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Mkdir(path, 0700))
	block := filepath.Join(path, "blocked")
	require.NoError(t, os.WriteFile(block, []byte("synthetic"), 0600))
	return block
}

// TestPER0057SweepMiddleFailure 页中一项失败时，前后两侧的成功件都要独立回填。
func TestPER0057SweepMiddleFailure(t *testing.T) {
	f, first, key := sweepFixture57(t)
	middle := f.extendSweep57(t, first, first+1)
	tail := f.extendSweep57(t, first+1, first+2)
	blockPrefix57(t, middle)
	_, err := RunDueUploadSweeps(f.ctx, f.db, f.keys, purgeDueAt)
	require.Error(t, err)
	require.Equal(t, "CLOSED", f.part57(first+1).State)
	f.assertSwept57(t, first, key)
	f.assertSwept57(t, first+2, tail)
}

// TestPER0057SweepGrowing 持续新增满页也要回绕，重试早期失败和中途才过期的上传。
func TestPER0057SweepGrowing(t *testing.T) {
	f, first, key := sweepFixture57(t)
	due := purgeDueAt.Add(time.Minute)
	f.db.HcmPerUpload.UpdateOneID(first).SetFirstAt(due.Add(-24 * time.Hour)).SetDeadline(due).ExecX(f.ctx)
	failed := f.extendSweep57(t, first, first+1)
	block := blockPrefix57(t, failed)
	tail := f.extendSweep57(t, first+1, first+500)
	done, err := RunDueUploadSweeps(f.ctx, f.db, f.keys, purgeDueAt)
	require.Error(t, err)
	require.Equal(t, 4, done)
	require.Equal(t, "READY", f.part57(first).State)
	require.Equal(t, "CLOSED", f.part57(first+1).State)
	f.assertSwept57(t, first+500, tail)
	// 恢复第一次失败的前缀，再加满五页；新到期的小号与失败项必须得到重扫。
	require.NoError(t, os.Remove(block))
	f.extendSweep57(t, first+500, first+1000)
	_, err = RunDueUploadSweeps(f.ctx, f.db, f.keys, due)
	require.NoError(t, err)
	f.assertSwept57(t, first, key)
	f.assertSwept57(t, first+1, failed)
}

// TestPER0057SweepCancelSeal 封闭已提交后停机，尚未开始的外删必须停止且不能确认已清。
func TestPER0057SweepCancelSeal(t *testing.T) {
	f, id, key := sweepFixture57(t)
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	cancelSealed57(f.db, cancel)
	done, err := RunDueUploadSweeps(ctx, f.db, f.keys, purgeDueAt)
	require.Error(t, err)
	require.Zero(t, done)
	require.Equal(t, "CLOSED", f.part57(id).State)
	area := perstore.PartArea{Tenant: 1, Upload: id}
	_, read := area.Sealed(key)
	require.NoError(t, read)
	require.ErrorIs(t, err, context.Canceled)
	// 必须释放文件互斥，下一次对账能删除并回填原分块。
	retry, stop := context.WithTimeout(f.ctx, 5*time.Second)
	defer stop()
	_, err = RunDueUploadSweeps(retry, f.db, f.keys, purgeDueAt)
	require.NoError(t, err)
	f.assertSwept57(t, id, key)
}

// cancelSealed57 只在数据库封闭成功后触发取消，不替代真实提交。
func cancelSealed57(db *ent.Client, cancel context.CancelFunc) {
	db.HcmPerUpload.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			tx, err := m.(*ent.HcmPerUploadMutation).Tx()
			if err != nil {
				return nil, err
			}
			// 先让封闭事务成功，再阻止进入文件删除。
			tx.OnCommit(func(c ent.Committer) ent.Committer {
				return ent.CommitFunc(func(ctx context.Context, tx *ent.Tx) error {
					err := c.Commit(ctx, tx)
					if err == nil {
						cancel()
					}
					return err
				})
			})
			return next.Mutate(ctx, m)
		})
	})
}
