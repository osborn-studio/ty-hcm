// 定时清扫必须由本企业现行批准的专用作业发起，不得提前执行。
package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	e "go-wind-admin/app/admin/service/internal/data/ent/hcmexecution"
	"go-wind-admin/app/admin/service/internal/perstore"
)

// TestPER0057SweepRegistration 只有准确的作业、现行修订和已到达的执行时刻可用于清理。
func TestPER0057SweepRegistration(t *testing.T) {
	for _, kind := range []string{"其他处理方", "未经批准", "过期修订", "未到预约", "调度超前"} {
		t.Run(kind, func(t *testing.T) {
			f, id, key := sweepFixture57(t)
			at := f.invalidJob57(kind)
			f.requireSweepRefused(t, id, key, at)
			if kind == "未到预约" {
				// 等于最早执行时刻即可重新取原作业，只有成功回填才计进度。
				count, err := RunDueUploadSweeps(f.ctx, f.db, f.keys, at.Add(time.Second))
				require.NoError(t, err)
				require.Equal(t, 1, count)
				f.assertSwept57(t, id, key)
			}
		})
	}
}

// invalidJob57 仅调整隔离库内为定时入口登记的合成指令或核准版本。
func (f *dueFixture56) invalidJob57(kind string) time.Time {
	job := f.db.HcmExecution.Query().Where(e.EffectKey("SWEEP")).OnlyX(f.ctx)
	switch kind {
	case "其他处理方":
		job.Update().SetHandlerCode("PER_TEST_MAINTAIN").ExecX(f.ctx)
	case "未经批准":
		f.db.HcmRevision.UpdateOneID(job.RevisionID).SetApprovalState("RETURNED").ExecX(f.ctx)
	case "过期修订":
		f.db.HcmCase.UpdateOneID(8).SetCurrentNo(2).ExecX(f.ctx)
	case "未到预约":
		// 上传已经到期，只让作业处于最早执行时刻之前。
		due := time.Now().UTC().Truncate(time.Second).Add(-time.Minute)
		job.Update().SetDueAt(due).ExecX(f.ctx)
		f.db.HcmPerUpload.Update().SetFirstAt(due.Add(-25 * time.Hour)).SetDeadline(due.Add(-time.Hour)).ExecX(f.ctx)
		return due.Add(-time.Second)
	case "调度超前":
		future := time.Now().UTC().AddDate(1, 0, 0)
		job.Update().SetDueAt(future).ExecX(f.ctx)
		return future.Add(time.Hour)
	}
	return purgeDueAt
}

// requireSweepRefused 作业不合格时不得封闭上传、改写回执或删除物理件。
func (f *dueFixture56) requireSweepRefused(t *testing.T, id int64, key string, at time.Time) {
	t.Helper()
	before := f.db.HcmPerUpload.GetX(f.ctx, id)
	part := f.part57(id)
	count, err := RunDueUploadSweeps(f.ctx, f.db, f.keys, at)
	require.Error(t, err)
	require.Zero(t, count)
	require.EqualExportedValues(t, before, f.db.HcmPerUpload.GetX(f.ctx, id))
	require.EqualExportedValues(t, part, f.part57(id))
	body, err := (perstore.PartArea{Tenant: 1, Upload: id}).Sealed(key)
	require.NoError(t, err)
	require.Equal(t, []byte("synthetic-part"), body)
}

// TestPER0057SweepAmbiguous 同一企业的两个账套各自登记，不能只按编号靠前的作业执行企业级清扫。
func TestPER0057SweepAmbiguous(t *testing.T) {
	f, id, key := sweepFixture57(t)
	f.extraSweepJob57(1)
	f.requireSweepRefused(t, id, key, purgeDueAt)
}
