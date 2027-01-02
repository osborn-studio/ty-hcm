// 在职名单的大文件排队办理，避免几份同时展开占满内存。
package server

import (
	"net/http"
	"time"
)

// openingQueue 排队最多等多久。一万行的名单约一秒办完，等五秒够前面几份办完。
const openingQueue = 5 * time.Second

// openingFiles 同时只展开一份大文件。20 MB 的名单展开时进程约占 420 MB，两份会接近后端的内存上限。
var openingFiles = newFileGate(1, openingQueue)

// fileGate 大文件的办理名额。
type fileGate struct {
	slot chan struct{} // 正在办的份数
	wait time.Duration // 排队最多等多久
}

// newFileGate 按份数和等待时间建立名额。
func newFileGate(size int, wait time.Duration) fileGate {
	return fileGate{slot: make(chan struct{}, size), wait: wait}
}

// enter 收正文以前先排队，等待时不占内存。返回的函数用来放开名额。
func (g fileGate) enter(w http.ResponseWriter, r *http.Request) (func(), bool) {
	if !rosterRequest(r) || r.ContentLength >= 0 && r.ContentLength <= plainBody {
		return func() {}, true
	}
	late := time.NewTimer(g.wait)
	defer late.Stop()
	select {
	case g.slot <- struct{}{}:
		return func() { <-g.slot }, true
	case <-r.Context().Done():
	case <-late.C:
	}
	rejectBusy(w)
	return nil, false
}

// rejectBusy 沿用人员接口已有的答复，页面会提示稍后再试，选好的文件不丢。
func rejectBusy(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Retry-After", "5")
	w.WriteHeader(http.StatusTooManyRequests)
	_, _ = w.Write([]byte(`{"code":429,"reason":"PER_BUSY","message":"请求较多，请稍后重试"}`))
}
