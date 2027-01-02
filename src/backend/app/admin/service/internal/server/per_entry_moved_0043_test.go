// 员工与经办同时办同一张入职单，后到的员工得到冲突提示；数据库真正故障仍报服务不可用。
package server_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// selfWrite43 员工的一次写入，路径和请求体在取消之前就已备好。
type selfWrite43 struct {
	path string // 本人入口
	body object // 带旧版本的请求
}

// writes43 备齐声明、保存、上传三段和答复，首段已受理并收齐分块，只差归单。
func (f filling71) writes43(t *testing.T) map[string]selfWrite43 {
	t.Helper()
	declare := f.v.selfChangeBody0035(t, nil, rand.Text())
	declare["truth"] = true
	raw := draftImage(t)
	begun, fresh := f.v.selfPhotoBase0035(t, "OTHER", raw), f.v.selfPhotoBase0035(t, "ENTRY_FORM", raw)
	f.self.call(t, "my-entry/photo", selfPhase0037(begun, "BEGIN"), 200)
	selfPhotoParts0037(t, f.self, begun, raw)
	// 答复动作在本人填写的单上也先核入口，取消后与其他写入同样提示。
	return map[string]selfWrite43{
		"DECLARE": {"my-entry/declare", declare},
		"SAVE":    {"my-entry/save", f.v.selfChangeBody0035(t, map[string]string{"phone": "+8613900000002"}, rand.Text())},
		"BEGIN":   {"my-entry/photo", selfPhase0037(fresh, "BEGIN")},
		"ATTACH":  {"my-entry/photo", selfPhase0037(begun, "ATTACH")},
		"CONFIRM": {"my-entry/answer", f.v.selfAnswerBody0035(t, selfAnswer0035{Action: "CONFIRM"})},
	}
}

// cancelCall43 经办先取得有效预览，返回可随时发出的取消请求。
func (f filling71) cancelCall43(t *testing.T) act69 {
	t.Helper()
	q := f.cancelInput43(t)
	q["proof"] = f.v.reader.call(t, approvalPath+"preview", q, 200)["proof"]
	q["requestId"] = rand.Text()
	return post69(t, f.v.reader, approvalPath+"change", q)
}

// conflict43 后到的人只看到状态已变化，不是服务不可用，也不是找不到。
func conflict43(t *testing.T, f *fixture, q selfWrite43) {
	t.Helper()
	require.Equal(t, "PER_CONFLICT", f.call(t, q.path, q.body, 409)["reason"])
}

// TestPER0043CancelledSelfHTTP 取消先办完，员工旧页的每种写入都提示状态已变化，不存在的单仍不可见。
func TestPER0043CancelledSelfHTTP(t *testing.T) {
	f := openFilling71(t)
	writes := f.writes43(t)
	require.Equal(t, 200, f.cancelCall43(t)())
	before := f.x.db.Client.HcmCommand.Query().CountX(f.x.ctx)
	for name, q := range writes {
		t.Run(name, func(t *testing.T) {
			conflict43(t, f.self, q)
			// 换成不存在的单号，不能借提示判断单据是否存在。
			q.body["caseId"] = "999999999"
			require.Equal(t, "PER_NOT_FOUND", f.self.call(t, q.path, q.body, 404)["reason"])
		})
	}
	// 被拒的写入不留受理记录，本人仍只看到已取消。
	require.Equal(t, before, f.x.db.Client.HcmCommand.Query().CountX(f.x.ctx))
	require.Equal(t, "CANCELLED", f.v.selfRead0037(t, f.self)["stage"])
}

// TestPER0043CancelQueueHTTP 员工已核过身份，排在取消之后才取得锁，必须得到冲突。
func TestPER0043CancelQueueHTTP(t *testing.T) {
	for _, name := range []string{"DECLARE", "SAVE", "ATTACH", "CONFIRM"} {
		t.Run(name, func(t *testing.T) {
			f := openFilling71(t)
			q := f.writes43(t)[name]
			got := ordered69(t, f.x.fixture, false, [2]act69{f.cancelCall43(t), post69(t, f.self, q.path, q.body)})
			require.Equal(t, [2]int{200, 409}, got)
		})
	}
}

// TestPER0043CancelDuringUploadHTTP 上传已核过页面版本，登记命令之前单据被取消，首段和归单都提示冲突。
func TestPER0043CancelDuringUploadHTTP(t *testing.T) {
	for _, name := range []string{"BEGIN", "ATTACH"} {
		t.Run(name, func(t *testing.T) {
			f := openFilling71(t)
			q, cancel := f.writes43(t)[name], f.cancelCall43(t)
			var fired atomic.Bool
			code := 0
			// 版次查询位于核对版本与登记命令之间，只在首次经过时插入真实取消。
			f.x.db.Client.HcmPerRetention.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
				return ent.QuerierFunc(func(ctx context.Context, v ent.Query) (ent.Value, error) {
					if !fired.Swap(true) {
						code = cancel()
					}
					return next.Query(ctx, v)
				})
			}))
			conflict43(t, f.self, q)
			require.Equal(t, 200, code)
		})
	}
}

// TestPER0043SelfFaultHTTP 保存途中任何一次入口查询断线都报服务不可用，不能冒充已被别人处理。
func TestPER0043SelfFaultHTTP(t *testing.T) {
	f := openFilling71(t)
	q := f.writes43(t)["SAVE"]
	raw, err := json.Marshal(q.body)
	ensure(t, err)
	left := f.breakAccess43()
	// 依次让第一次、第二次直至最后一次查询失败，全部走完后同一请求正常保存。
	for n := int64(1); ; n++ {
		left.Store(n)
		code, got := selfPost43(t, f.self, q.path, raw)
		if left.Load() > 0 {
			require.Equal(t, 200, code, got)
			require.Greater(t, n, int64(3))
			return
		}
		require.Equal(t, 503, code, fmt.Sprintf("第 %d 次查询断线：%v", n, got))
		require.Equal(t, "PER_UNAVAILABLE", got["reason"])
	}
}

// breakAccess43 让接下来第 n 次入口查询断线，n 由返回的计数设定，计数仍大于零说明本次请求没有走到那一次。
func (f filling71) breakAccess43() *atomic.Int64 {
	left := new(atomic.Int64)
	f.x.db.Client.HcmPerEntryAccess.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, v ent.Query) (ent.Value, error) {
			if left.Add(-1) == 0 {
				return nil, errors.New("合成数据库断线")
			}
			return next.Query(ctx, v)
		})
	}))
	return left
}

// selfPost43 返回真实状态码与正文，由调用方判断本次故障的结果。
func selfPost43(t *testing.T, f *fixture, path string, raw []byte) (int, object) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/"+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, req)
	var got object
	ensure(t, json.Unmarshal(out.Body.Bytes(), &got))
	return out.Code, got
}
