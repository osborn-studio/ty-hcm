// 停机时没办完的导出和导入，重启后再查进度要能办完，不丢单也不重复。
package server_test

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/pkg/entgo/viewer"
)

// stopProbe 让一种文件的登记停在提交前，再模拟进程退出，使任务留在处理中。
type stopProbe struct {
	entered chan struct{} // 任务已领取并停在提交前
	exit    chan struct{} // 关闭后模拟进程已经退出
	release func()        // 放行被拦住的任务，重复调用没有影响
	once    atomic.Bool   // 只拦住第一次，重启后的任务照常办理
	down    atomic.Bool   // 进程退出后旧任务不能再写入失败结论
}

// installStop 在隔离库上挂钩，拦住指定种类的文件，并接上退出后的处理。
func installStop(t *testing.T, db *ent.Client, kind string) *stopProbe {
	t.Helper()
	p := &stopProbe{entered: make(chan struct{}), exit: make(chan struct{})}
	p.release = sync.OnceFunc(func() { close(p.exit) })
	// 断言提前失败时也要放行，否则任务占着事务，隔离库清理会卡住。
	t.Cleanup(p.release)
	db.HcmPerArtifact.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			// 只拦第一次登记成品，受理清单和源文件不受影响。
			if got, _ := m.Field("kind"); got == kind && !p.once.Swap(true) {
				close(p.entered)
				<-p.exit
				return nil, errors.New("模拟进程退出")
			}
			return next.Mutate(ctx, m)
		})
	})
	db.HcmPerBatch.Use(p.blockFailure)
	return p
}

// blockFailure 进程退出以后，旧任务不能再登记失败结论。
func (p *stopProbe) blockFailure(next ent.Mutator) ent.Mutator {
	return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
		// 退出之前的登记照常放行。
		if state, _ := m.Field("state"); state == "FAILED" && p.down.Load() {
			return nil, errors.New("模拟进程退出")
		}
		return next.Mutate(ctx, m)
	})
}

// stop 任务在办时等待会到时限，随后按进程退出处理，返回仍在处理中的原批。
func (p *stopProbe) stop(t *testing.T, db *ent.Client) *ent.HcmPerBatch {
	t.Helper()
	select {
	case <-p.entered:
	case <-time.After(20 * time.Second):
		t.Fatal("任务没有开始")
	}
	// 任务还停在提交前，等待只能到时限。
	limit, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, directory.WaitPersonnelJobs(limit), context.DeadlineExceeded)
	// 旧任务的事务回滚，也写不进失败结论，与进程被结束时相同。
	p.down.Store(true)
	p.release()
	require.NoError(t, directory.WaitPersonnelJobs(t.Context()))
	p.down.Store(false)
	// 没办完的任务留着租约，别的批次都已经结清。
	return db.HcmPerBatch.Query().Where(hcmperbatch.LeaseUntilNotNil()).OnlyX(viewer.NewSystemViewerContext(t.Context()))
}

// expireLease 只把隔离样本的租约推到过去，代替两分钟的真实等待。
func expireLease(t *testing.T, db *ent.Client, b *ent.HcmPerBatch) {
	t.Helper()
	db.HcmPerBatch.UpdateOneID(b.ID).Where(hcmperbatch.Version(b.Version)).SetVersion(b.Version + 1).
		SetLeaseUntil(b.CreatedAt.Add(time.Microsecond)).ExecX(viewer.NewSystemViewerContext(t.Context()))
}

// TestPERStopImportRecover 停机时导入没办完，重启后按原请求号查进度能办完，批次和报告各一份。
func TestPERStopImportRecover(t *testing.T) {
	t.Setenv("PLAT_PER_MATERIAL_DIR", t.TempDir())
	f := importSession(t)
	p := installStop(t, f.db.Client, "REPORT")
	q := importSample()
	accepted := f.call(t, importPath+"upload", q, 200)
	b := p.stop(t, f.db.Client)
	require.Equal(t, "CHECKING", b.State)
	expireLease(t, f.db.Client, b)
	restartPersonnel(t, f)
	checkRecovery(t, f, q, accepted)
}

// TestPERStopExportRecover 停机时花名册导出没办完，重启后按原请求号查进度能办完，仍是原批次。
func TestPERStopExportRecover(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: dailyCatalog61})
	openFirst60(t, x)
	perDirect(t, x.fixture, x.maker.User.UserID, "handle")
	perDirect(t, x.fixture, x.maker.User.UserID, "export")
	p := installStop(t, x.db.Client, "ROSTER")
	accepted := x.stopExport(t)
	b := p.stop(t, x.db.Client)
	require.Equal(t, "PROCESSING", b.State)
	expireLease(t, x.db.Client, b)
	restartPersonnel(t, x.reader)
	// 完成回执沿用原请求号和原批次号，行数与受理时相同。
	srv := httptest.NewServer(x.reader.http)
	defer srv.Close()
	out := requireExportCompleted(t, srv, x.reader.token, accepted)
	require.Equal(t, float64(1), out["rows"])
	require.Equal(t, 1, x.db.Client.HcmPerBatch.Query().Where(hcmperbatch.Kind("EXPORT")).CountX(x.ctx))
}

// stopExport 从页面使用的花名册入口受理一次导出，返回受理回执。
func (x *formal0037) stopExport(t *testing.T) object {
	t.Helper()
	page := checkDaily61(t, x, "ACTIVE", 1)
	srv := httptest.NewServer(x.reader.http)
	defer srv.Close()
	q := object{"day": x.day, "tab": "ACTIVE", "snapshot": page["snapshot"], "requestId": rand.Text(), "fields": []string{"staffNo", "name"}}
	got := exportPost(srv, x.reader.token, dailyPath61+"export", q)
	return requireExportAccepted(t, got, object{"requestId": q["requestId"], "kind": "EXPORT"})
}
