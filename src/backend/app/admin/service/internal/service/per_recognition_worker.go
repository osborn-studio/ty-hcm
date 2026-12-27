// 后台识别轮次从服务器当前版本扫描任务，限并发执行并把结果写回既有识别仓储。
package service

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
)

// 每轮只扫描有限页和并发执行，极端积压留待后续轮次继续。
const (
	recognitionDocketPage = 20 // 单页读取的当前办理稿数
	recognitionScanPages  = 8  // 单轮最多向前扫描的页数
)

// RecognitionWorker 只持有部署配置和资料仓储，不接收页面提交的识别结果。
type RecognitionWorker struct {
	DB        *ent.Client                 // 唯一服务数据库连接
	Materials func(int64) data.SecretRepo // 按企业装配的资料仓储
	Config    LocalRecognition            // 启动时装配的本机识别配置
	Lease     time.Duration               // 单任务领取租期
	mu        sync.Mutex                  // 保护翻页游标
	cursor    int64                       // 下一轮继续扫描的原单编号
}

// NewRecognitionWorker 仅由服务启动装配构造，租期至少保留一分钟以覆盖重启。
func NewRecognitionWorker(db *ent.Client, materials func(int64) data.SecretRepo, cfg LocalRecognition, lease time.Duration) *RecognitionWorker {
	if lease <= 0 {
		lease = time.Minute
	}
	return &RecognitionWorker{DB: db, Materials: materials, Config: cfg, Lease: lease}
}

// Round 执行一轮扫描与识别，配置停用或没有新版本时返回零且不取照片。
func (w *RecognitionWorker) Round(ctx context.Context, at time.Time) (int, error) {
	if w == nil || w.DB == nil || w.Materials == nil || !w.Config.Enabled || at.IsZero() {
		return 0, nil
	}
	jobs, from, err := w.collect(ctx, at)
	if err != nil || len(jobs) == 0 {
		return 0, err
	}
	count := w.dispatch(ctx, jobs)
	// 上下文到期时回到本轮起点，未处理的任务留待下一轮继续。
	if ctx.Err() != nil {
		w.restoreCursor(from)
	}
	return count, nil
}

// collect 连续翻页直到找到可执行任务或到达本轮页数上限，返回本页起始游标。
func (w *RecognitionWorker) collect(ctx context.Context, at time.Time) ([]per.PhotoRequest, int64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for range recognitionScanPages {
		from := w.cursor
		jobs, next, err := data.ScanRecognitionJobs(ctx, w.DB, at, w.Config.version(), from, recognitionDocketPage)
		if err != nil {
			return nil, from, err
		}
		w.cursor = next
		if len(jobs) > 0 || next == 0 {
			return jobs, from, nil
		}
	}
	return nil, 0, nil
}

// restoreCursor 在上下文取消时回退到本页起点，避免跳过未办任务。
func (w *RecognitionWorker) restoreCursor(from int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.cursor = from
}

// dispatch 用固定数量工作协程消费任务，实际并发不超过配置上限。
func (w *RecognitionWorker) dispatch(ctx context.Context, jobs []per.PhotoRequest) int {
	slots := max(1, w.Config.Slots)
	if slots > len(jobs) {
		slots = len(jobs)
	}
	queue := make(chan per.PhotoRequest)
	var wg sync.WaitGroup
	var done atomic.Int64
	// 固定数量工作协程共享同一队列，保证同时识别不超限。
	for range slots {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range queue {
				if w.runJob(ctx, job) == nil {
					done.Add(1)
				}
			}
		}()
	}
	for _, job := range jobs {
		if ctx.Err() != nil {
			break
		}
		queue <- job
	}
	close(queue)
	wg.Wait()
	return int(done.Load())
}

// runJob 只通过既有识别服务执行本机读取和回写，异常不外露敏感内容。
func (w *RecognitionWorker) runJob(ctx context.Context, j per.PhotoRequest) error {
	store := w.Materials(j.Tenant)
	if store.DB == nil || store.Keys == nil {
		return errRecognition
	}
	repo := data.BackgroundRecognition(store, w.Config.version(), w.Lease)
	_, err := NewRecognitionService(repo, w.Config).Run(ctx, j)
	return err
}
