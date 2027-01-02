// 收请求的时限。慢得不正常的连接由服务自己断开，不只靠前面的网关。
package server

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"time"
)

const (
	// headerWait 收完请求头的默认时限。请求头最多几 KB，手机网络也用不了 10 秒。
	headerWait = 10 * time.Second
	// uploadWait 收完带照片的大请求的默认时限。单张照片原件最大 20 MB，编码后约 27 MB，
	// 5 分钟内收完只要每秒约 93 KB。10 MB 的照片每秒约 47 KB 就够。
	uploadWait = 5 * time.Minute
	// plainWait 普通请求正文最大 64 KB，30 秒收不完就断开。
	plainWait = 30 * time.Second
	// idleWait 两次请求之间最多空闲多久。比网关保留连接的 2 分钟长，避免网关用到刚断开的连接。
	idleWait = 3 * time.Minute
)

// errReadLimits 只说明涉及的变量和范围，不回显填写的内容。
var errReadLimits = errors.New("PLAT_READ_HEADER_TIMEOUT 须为 1s 到 1m，PLAT_READ_BODY_TIMEOUT 须为 30s 到 30m，写法如 10s、5m")

// readLimits 一次请求从连上到收完的时限。
type readLimits struct {
	header time.Duration // 收完请求头的时限
	body   time.Duration // 收完带照片的大请求的时限，普通请求另有更短的上限
}

// site 一个服务实例的监听地址和收请求时限。
type site struct {
	addr   string     // 监听地址
	limits readLimits // 收请求的时限
}

// defaultLimits 没有另外配置时使用的时限。
func defaultLimits() readLimits { return readLimits{header: headerWait, body: uploadWait} }

// readTimeouts 读取两项时限，没有设置的用默认值。写错时拒绝启动，不悄悄改用默认值。
func readTimeouts(env func(string) string) (readLimits, error) {
	header, err := waitFrom(env("PLAT_READ_HEADER_TIMEOUT"), headerWait, time.Second, time.Minute)
	if err != nil {
		return readLimits{}, err
	}
	// 带照片的请求不能比普通请求的时限还短。
	body, err := waitFrom(env("PLAT_READ_BODY_TIMEOUT"), uploadWait, plainWait, 30*time.Minute)
	return readLimits{header: header, body: body}, err
}

// waitFrom 解析一项时限，两端都可以取。不接受 0 和负数，时限不能关掉。
func waitFrom(raw string, normal, low, top time.Duration) (time.Duration, error) {
	if raw == "" {
		return normal, nil
	}
	wait, err := time.ParseDuration(raw)
	if err != nil || wait < low || wait > top {
		return 0, errReadLimits
	}
	return wait, nil
}

// apply 请求头和空闲时限由标准库执行，到时直接断开。正文不用标准库的总时限，
// 因为它在正文收完以后还会计时，会打断时间长的导入和导出。
func (l readLimits) apply(s *http.Server) {
	s.ReadHeaderTimeout, s.IdleTimeout = l.header, idleWait
}

// guard 放在最外层，正文开始接收前定下时限，没有读正文就返回的请求也受它约束。
func (l readLimits) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil && r.Body != http.NoBody {
			wait := l.body
			if bodyCap(r) == plainBody {
				wait = min(wait, plainWait)
			}
			// 只有测试用的内存应答不支持时限，真实连接都支持。
			_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(wait))
		}
		next.ServeHTTP(w, r)
	})
}

// receiveBody 先把正文收完，再开始计算 10 秒的办理时限，手机网络慢时不会一收完就超时。
// 收完后取消时限，后面办理和下载多久都不受影响。
func receiveBody(w http.ResponseWriter, r *http.Request, size int) bool {
	if r.Body == nil || r.Body == http.NoBody {
		return true
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, int64(size)))
	if refuseBody(w, r, err) {
		return false
	}
	// 收不完时保留时限，标准库清理剩余内容时也不会一直等。
	if err == nil {
		_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
	}
	r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(raw), failedRead{err}))
	return true
}

// refuseBody 到时没收完和名单太大当场说明原因，其他错误留给业务读取时给出。
func refuseBody(w http.ResponseWriter, r *http.Request, err error) bool {
	if errors.Is(err, os.ErrDeadlineExceeded) {
		rejectSlow(w)
		return true
	}
	// 名单没有先说明长度时，收到上限才知道太大。
	var large *http.MaxBytesError
	if rosterRequest(r) && errors.As(err, &large) {
		rejectLarge(w)
		return true
	}
	return false
}

// failedRead 把超过大小、中途断开等错误留到业务读取时再给出，原来的答复不变。
type failedRead struct {
	err error // 收正文时的错误，收完时为空
}

// Read 不再给出内容，只给出结尾或原来的错误。
func (f failedRead) Read([]byte) (int, error) {
	if f.err == nil {
		return 0, io.EOF
	}
	return 0, f.err
}

// rejectSlow 到时还没收完，说明原因。没有收完的连接由标准库在答复后断开。
func rejectSlow(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusRequestTimeout)
	_, _ = w.Write([]byte(`{"code":408,"reason":"REQUEST_TIMEOUT","message":"网络太慢，内容没有收完。请换个网络再试"}`))
}
