// 存活和就绪检查只供部署内部探测，不进接口契约，也不返回版本、库名和错误原文。
package server

import (
	"context"
	"io"
	"log"
	"net/http"
	"sync/atomic"
	"time"

	khttp "github.com/go-kratos/kratos/v2/transport/http"
)

const (
	healthPath = "/healthz"      // 进程能应答即成功
	readyPath  = "/readyz"       // 数据库可用才成功
	readyLimit = 2 * time.Second // 一次就绪检查最长等待时间
)

// readiness 同一时刻只做一次就绪检查，避免探测占满连接池。
type readiness struct {
	check func(context.Context) error // 实际检查，由数据库提供
	busy  chan struct{}               // 容量为一，占用期间其余探测等待或超时
	down  atomic.Bool                 // 上次是否不可用，只在变为不可用时记日志
}

// RegisterHealth 注册存活和就绪两个检查，不返回版本、库名或错误原文。
func RegisterHealth(s *khttp.Server, ready func(context.Context) error) {
	state := &readiness{check: ready, busy: make(chan struct{}, 1)}
	s.HandleFunc(healthPath, func(w http.ResponseWriter, r *http.Request) {
		replyHealth(w, r, func(context.Context) error { return nil })
	})
	s.HandleFunc(readyPath, func(w http.ResponseWriter, r *http.Request) {
		replyHealth(w, r, state.probe)
	})
}

// isHealthRequest 只按完整路径识别，相近路径仍写访问日志。
func isHealthRequest(r *http.Request) bool {
	return r.URL.Path == healthPath || r.URL.Path == readyPath
}

// replyHealth 只接受读取请求，应答只有固定文字。
func replyHealth(w http.ResponseWriter, r *http.Request, probe func(context.Context) error) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	text := "ok"
	// 失败原因由检查一方记录，不写进应答。
	if err := probe(r.Context()); err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		text = "unavailable"
	}
	_, _ = io.WriteString(w, text)
}

// probe 执行一次就绪检查，由可用变为不可用时只记录错误类型。
func (h *readiness) probe(parent context.Context) error {
	err := h.run(parent)
	if err == nil {
		h.down.Store(false)
		return nil
	}
	// 探测每隔几秒一次，连续失败不重复写日志。
	if !h.down.Swap(true) {
		log.Printf("PLAT_NOT_READY %T", err)
	}
	return err
}

// run 到时限就返回，检查函数卡住时也不拖住应答。
func (h *readiness) run(parent context.Context) error {
	// 探测方提前断开不代表数据库故障，时限只由这里决定。
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), readyLimit)
	defer cancel()
	select {
	case h.busy <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	done := make(chan error, 1)
	// 卡住的检查一直占用名额，后续探测不会再开新连接。
	go func() {
		defer func() { <-h.busy }()
		done <- h.check(ctx)
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
