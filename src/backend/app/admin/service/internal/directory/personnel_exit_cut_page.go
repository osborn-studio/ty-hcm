// 轮转只决定下次从哪里扫描。授权、租约和成功回执始终以锁内数据库事实为准。
package directory

import (
	"context"
	"sync"
	"weak"

	"go-wind-admin/app/admin/service/internal/data/ent"
	d "go-wind-admin/app/admin/service/internal/data/ent/hcmperdelivery"
)

// cutPage 每趟扫描冻结上界，防止持续新入队使前部失败意图得不到重试。
type cutPage struct {
	after int64 // 本趟最后尝试的意图，失败也推进。
	end   int64 // 本趟开始时已到期意图的最大编号。
}

// cutPages 进程重启从队首复查。弱引用不延长已关闭数据库的生命周期。
var cutPages = struct {
	sync.Mutex
	pages map[weak.Pointer[ent.Client]]cutPage // 每个独立数据库客户端一份扫描位置。
}{pages: make(map[weak.Pointer[ent.Client]]cutPage)}

// currentCutPage 只保护扫描位置的读写，不串行化数据库操作。
func currentCutPage(db *ent.Client) cutPage {
	cutPages.Lock()
	defer cutPages.Unlock()
	for client := range cutPages.pages {
		if client.Value() == nil {
			delete(cutPages.pages, client)
		}
	}
	return cutPages.pages[weak.Make(db)]
}

// advance 并发轮次不得用过时的扫描位置覆盖另一轮进度，整趟完成后从头重新查到期项。
func (p cutPage) advance(db *ent.Client, next cutPage) {
	cutPages.Lock()
	defer cutPages.Unlock()
	key := weak.Make(db)
	if cutPages.pages[key] != p {
		return
	}
	if next.after >= next.end {
		delete(cutPages.pages, key)
		return
	}
	cutPages.pages[key] = next
}

// scan 按本趟固定上界取一页。新到期、重试及扫描中出现的较早编号都留到下一趟。
func (p cutPage) scan(ctx context.Context, db *ent.Client, due *ent.HcmPerDeliveryQuery) (int, error) {
	next := p
	if next.end == 0 {
		end, err := due.Clone().Order(ent.Desc(d.FieldID)).FirstID(ctx)
		if ent.IsNotFound(err) {
			return 0, nil
		}
		if err != nil {
			return 0, err
		}
		next.end = end
	}
	// 只记真正收到执行机会的项，预算耗尽时不跳过余下意图。
	tasks, err := due.Where(d.IDGT(p.after), d.IDLTE(next.end)).Order(ent.Asc(d.FieldID)).Limit(exitCutBatch).All(ctx)
	if err != nil {
		return 0, err
	}
	done, err := next.runCutBatch(ctx, db, tasks)
	p.advance(db, next)
	return done, err
}
