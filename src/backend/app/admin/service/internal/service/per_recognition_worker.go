// 后台识别轮次从服务器当前版本扫描任务，限并发执行并把结果写回既有识别仓储。
package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/per"
)

// 每轮只扫描有限页和并发执行，极端积压留待后续轮次继续。
const (
	recognitionDocketPage = 20 // 单页读取的当前办理稿数
	recognitionScanPages  = 8  // 单轮最多向前扫描的页数
	// 用途密钥不齐的固定报警分类，后接企业号，不记密钥、缺项或资料。
	recognitionMaterialsAlarm = "PER_RECOGNITION_MATERIALS_MISSING"
)

// errRecognitionMaterials 本企业识别用到的用途密钥不齐，任务留待补齐后的下一轮，调度方据此报警。
var errRecognitionMaterials = fmt.Errorf("%w；本企业识别用途密钥不齐", errRecognition)

// RecognitionWorker 只持有部署配置和资料仓储，不接收页面提交的识别结果。
type RecognitionWorker struct {
	DB        *ent.Client                 // 唯一服务数据库连接
	Materials func(int64) data.SecretRepo // 按企业装配的资料仓储
	Config    LocalRecognition            // 启动时装配的本机识别配置
	Lease     time.Duration               // 单任务领取租期
	slot      chan struct{}               // 跨任务共享的本地执行位
	guard     data.RecognitionGuard       // 跨任务共享的前台等价资格守卫
	mu        sync.Mutex                  // 保护翻页游标
	cursor    int64                       // 下一轮继续扫描的原单编号
}

// NewRecognitionWorker 仅由服务启动装配构造，租期至少保留一分钟以覆盖重启。
func NewRecognitionWorker(db *ent.Client, materials func(int64) data.SecretRepo, cfg LocalRecognition, lease time.Duration) *RecognitionWorker {
	if lease <= 0 {
		lease = time.Minute
	}
	// 轮到任务数受同一执行位限制，超时未退出的读取继续占位。
	slot := make(chan struct{}, max(1, cfg.Slots))
	return &RecognitionWorker{DB: db, Materials: materials, Config: cfg, Lease: lease,
		slot: slot, guard: directory.BackgroundRecognitionGuard(db, cfg.version())}
}

// Round 执行一轮扫描与识别，配置停用或没有新版本时返回零且不取照片。
func (w *RecognitionWorker) Round(ctx context.Context, at time.Time) (int, error) {
	if w == nil || w.DB == nil || w.Materials == nil || !w.Config.Enabled || at.IsZero() || !recognitionWiringReady(w.Materials(0)) {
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
		jobs, next, err := data.ScanRecognitionJobs(ctx, w.DB, data.RecognitionScan{At: at, Engine: w.Config.version(), After: from, Dockets: recognitionDocketPage})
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

// recognitionPool 是一次轮次的固定并发执行器及结果计数。
type recognitionPool struct {
	worker  *RecognitionWorker    // 任务执行者
	ctx     context.Context       // 本轮限时上下文
	queue   chan per.PhotoRequest // 待执行任务
	done    atomic.Int64          // 成功返回数量
	alarmed sync.Map              // 本轮已报警的企业，同一企业每轮只报一次
	wg      sync.WaitGroup        // 工作协程集合
}

// dispatch 用固定数量工作协程消费任务，实际并发不超过配置上限。
func (w *RecognitionWorker) dispatch(ctx context.Context, jobs []per.PhotoRequest) int {
	// 未配置并发上限时仍只启动一个工作协程。
	slots := max(1, w.Config.Slots)
	if slots > len(jobs) {
		slots = len(jobs)
	}
	pool := &recognitionPool{worker: w, ctx: ctx, queue: make(chan per.PhotoRequest)}
	pool.start(slots)
	pool.feed(jobs)
	close(pool.queue)
	pool.wg.Wait()
	return int(pool.done.Load())
}

// start 启动固定数量工作协程，共享同一任务队列。
func (p *recognitionPool) start(slots int) {
	for range slots {
		p.wg.Add(1)
		go p.work()
	}
}

// work 逐个消费队列任务，失败不中断其他任务，其他企业照常办理。
func (p *recognitionPool) work() {
	defer p.wg.Done()
	for job := range p.queue {
		err := p.worker.runJob(p.ctx, job)
		switch {
		case err == nil:
			p.done.Add(1)
		case errors.Is(err, errRecognitionMaterials):
			p.alarm(job.Tenant)
		}
	}
}

// alarm 用途密钥不齐时只记固定分类和企业号，同一企业每轮只报一次。
func (p *recognitionPool) alarm(tenant int64) {
	if _, seen := p.alarmed.LoadOrStore(tenant, struct{}{}); !seen {
		log.Printf("%s tenant=%d", recognitionMaterialsAlarm, tenant)
	}
}

// feed 顺序投递任务，上下文到期后不再投递新任务。
func (p *recognitionPool) feed(jobs []per.PhotoRequest) {
	for _, job := range jobs {
		if p.ctx.Err() != nil {
			return
		}
		p.queue <- job
	}
}

// runJob 只通过既有识别服务执行本机读取和回写，异常不外露敏感内容。
func (w *RecognitionWorker) runJob(ctx context.Context, j per.PhotoRequest) error {
	store, err := w.materials(j)
	if err != nil {
		return err
	}
	repo := data.BackgroundRecognition(store, w.Config.version(), w.Lease, w.guard)
	_, err = w.service(repo).Run(ctx, j)
	if err != nil {
		// 执行期间撤钥也按密钥不齐报警，不能耗尽普通失败重试。
		if _, current := w.materials(j); errors.Is(current, errRecognitionMaterials) {
			return current
		}
	}
	return err
}

// materials 领取前按本企业核对识别用到的每一种用途密钥，缺任一种都不领取、不解密、不送识别。
func (w *RecognitionWorker) materials(j per.PhotoRequest) (data.SecretRepo, error) {
	if w.Materials == nil {
		return data.SecretRepo{}, errRecognition
	}
	store := w.Materials(j.Tenant)
	if store.DB == nil {
		return data.SecretRepo{}, errRecognition
	}
	// 整本缺失或缺任一种用途都按密钥不齐拦下，留待补齐后的下一轮。
	if store.Keys == nil || data.RecognitionMaterials(store, j.Tenant) != nil {
		return data.SecretRepo{}, errRecognitionMaterials
	}
	return store, nil
}

// service 让同一工作器的全部任务共享执行位，超时未退出的读取继续占位。
func (w *RecognitionWorker) service(repo RecognitionStore) *RecognitionService {
	return newRecognitionService(repo, w.Config, w.slot)
}
