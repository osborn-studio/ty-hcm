// 停机时等待导出和导入，只用假任务核对登记、等待和时限，不连接数据库。
package directory

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
)

// briefly 返回一个很快到时限的上下文，用来确认仍有任务在办。
func briefly(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	t.Cleanup(cancel)
	return ctx
}

// TestPersonnelJobsIdle 没有任务时立刻返回，上下文已经结束也不算超时。
func TestPersonnelJobsIdle(t *testing.T) {
	var g personnelJobGroup
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.NoError(t, g.wait(ctx))
}

// TestPersonnelJobsWait 有多个任务时等到最后一个办完才返回。
func TestPersonnelJobsWait(t *testing.T) {
	var g personnelJobGroup
	first, last := make(chan struct{}), make(chan struct{})
	g.start(func() { <-first })
	g.start(func() { <-last })
	done := make(chan error, 1)
	go func() { done <- g.wait(t.Context()) }()
	// 只结束一个时还不能返回。
	close(first)
	select {
	case <-done:
		t.Fatal("还有任务在办就返回了")
	case <-time.After(50 * time.Millisecond):
	}
	close(last)
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("任务都办完了仍没有返回")
	}
}

// TestPersonnelJobsTimeout 到时限就返回，任务不被打断，之后仍能自己办完。
func TestPersonnelJobsTimeout(t *testing.T) {
	var g personnelJobGroup
	release, finished := make(chan struct{}), make(chan struct{})
	g.start(func() {
		<-release
		close(finished)
	})
	require.ErrorIs(t, g.wait(briefly(t)), context.DeadlineExceeded)
	// 返回以后任务仍在等待放行，没有被取消。
	select {
	case <-finished:
		t.Fatal("等待超时不应结束任务")
	default:
	}
	close(release)
	require.NoError(t, g.wait(t.Context()))
	<-finished
}

// TestPersonnelJobsConcurrent 强制关闭连接后旧请求可能还在登记任务，与等待并行时不能崩溃。
func TestPersonnelJobsConcurrent(t *testing.T) {
	var g personnelJobGroup
	stop := make(chan struct{})
	for range 4 {
		go func() {
			// 持续登记瞬间结束的任务，让计数反复从零增加再归零。
			for {
				select {
				case <-stop:
					return
				default:
					g.start(func() {})
				}
			}
		}()
	}
	// 一边登记一边反复等待，不能崩溃也不能卡住。
	for range 2000 {
		_ = g.wait(t.Context())
	}
	close(stop)
}

// fillSlots 占满一种任务的本地名额，新任务只能排队，返回放行函数。
func fillSlots(slots chan struct{}) func() {
	for range cap(slots) {
		slots <- struct{}{}
	}
	return func() {
		for range cap(slots) {
			<-slots
		}
	}
}

// requireJobTracked 任务排队期间停机会等它，放行后能等到结束。
func requireJobTracked(t *testing.T, slots chan struct{}, schedule func()) {
	t.Helper()
	require.NoError(t, WaitPersonnelJobs(t.Context()))
	release := fillSlots(slots)
	schedule()
	err := WaitPersonnelJobs(briefly(t))
	release()
	require.ErrorIs(t, err, context.DeadlineExceeded, "任务没有登记，停机时不会等它")
	require.NoError(t, WaitPersonnelJobs(t.Context()))
}

// TestPersonnelJobsSchedule 导出和导入的正式入口都要登记。没有会话的任务放行后会自己结束。
func TestPersonnelJobsSchedule(t *testing.T) {
	s := SelfAccess{Store: &roles.Store{}, User: identity.Actor{}}
	t.Run("导出", func(t *testing.T) {
		requireJobTracked(t, exportWorkers, func() {
			s.scheduleExport("stop", &api.PersonnelExportReply{State: "RECEIVED", BatchId: "71"})
		})
	})
	t.Run("导入", func(t *testing.T) {
		q := &api.PersonnelImportQueryRequest{ObjectId: "a", RequestId: "stop"}
		requireJobTracked(t, importWorkers, func() {
			s.scheduleImport(q, &api.PersonnelImportProgressReply{State: "RECEIVED", BatchId: "72"})
		})
	})
}
