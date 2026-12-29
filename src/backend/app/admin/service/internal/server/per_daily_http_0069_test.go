//go:build perload

// 五十个独立账号经本机 TCP 访问同一版正式日名册，运行结束关闭监听。
package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/localdb"
)

// TestPER0069DailyHTTP 仅显式测量时启动，复用原窗口和分位算法，失败后仍核重启。
func TestPER0069DailyHTTP(t *testing.T) {
	if os.Getenv("PER_0069_MODE") != "measure" {
		t.Skip("仅限显式正式测量")
	}
	x := startFormalWith0037(t, formalOptions0037{Extend: photoStoreCatalog63})
	openFirst60(t, x)
	perDirect(t, x.fixture, x.maker.User.UserID, "storeView")
	seedDaily69(t, x)
	probeFirst69(t, x)
	measureHTTP69(t, x, usersDaily69(t, x, "storeView"))
	restartDaily69(t, x)
}

// measureHTTP69 预热和五分钟测量使用同一监听与相同的登录。
func measureHTTP69(t *testing.T, x *formal0037, users []*fixture) {
	t.Helper()
	srv := httptest.NewServer(x.reader.http)
	defer srv.Close()
	// 先独立核实每个登录，再进入同步预热和正式窗口。
	readers := make([]func(context.Context, bool) error, len(users))
	for i, f := range users {
		c := &dailyHTTP69{srv: srv, token: f.token, day: x.day}
		c.probe(t)
		readers[i] = c.read
	}
	localdb.MeasureDaily69(t, readers)
}

// probeFirst69 在准备其余账号前先核实样本可按正式入口读取。
func probeFirst69(t *testing.T, x *formal0037) {
	t.Helper()
	srv := httptest.NewServer(x.reader.http)
	defer srv.Close()
	(&dailyHTTP69{srv: srv, token: x.reader.token, day: x.day}).probe(t)
}

// usersDaily69 使用审核人夹具的开户注册和直授路径，每人只授予测量所需动作。
func usersDaily69(t *testing.T, x *formal0037, actions ...string) []*fixture {
	t.Helper()
	users := []*fixture{x.reader}
	seen := map[string]bool{x.reader.token: true}
	// 逐一通过真实登录取得独立令牌，不能共享管理员会话。
	for i := 1; i < 50; i++ {
		f := reviewAgent28(t, x, fmt.Sprintf("load%d", i), actions...)
		require.False(t, seen[f.token])
		seen[f.token] = true
		users = append(users, f)
	}
	return users
}

// restartDaily69 关闭原监听后重建身份、人员服务和监听，重新登录并查询。
func restartDaily69(t *testing.T, x *formal0037) {
	t.Helper()
	restartPersonnel(t, x.reader)
	srv := httptest.NewServer(x.reader.http)
	defer srv.Close()
	c := &dailyHTTP69{srv: srv, token: x.reader.token, day: x.day}
	c.probe(t)
	t.Log("重启重登后名册和详情均通过")
}

// dailyHTTP69 每个账号只使用自身上一页返回的快照和行键。
type dailyHTTP69 struct {
	handler  http.Handler     // 仅分配数据库端口时走进程内 HTTP。
	srv      *httptest.Server // 回环监听。
	token    string           // 当前用户会话。
	day      string           // 公司业务日。
	key      string           // 名册返回的行键。
	snapshot string           // 当页授权快照。
	staff    string           // 原始文本工号。
}

// probe 实测前和重启后核对同一套查询。
func (c *dailyHTTP69) probe(t *testing.T) {
	t.Helper()
	ensure(t, c.read(t.Context(), false))
	ensure(t, c.read(t.Context(), true))
}

// read 精确核验状态和响应内容，网络错误、限流和业务错误均不计入成功。
func (c *dailyHTTP69) read(ctx context.Context, detail bool) error {
	path, q := "list", object{"day": c.day, "tab": "ACTIVE", "size": 20}
	if detail {
		path, q["snapshot"], q["key"] = "detail", c.snapshot, c.key
	}
	return c.request(ctx, dailyPath61+path, q, func(resp *http.Response) error { return c.verify(resp, detail) })
}

// request 名册和人事页面使用同一认证头与响应处理。
func (c *dailyHTTP69) request(ctx context.Context, path string, q object, verify func(*http.Response) error) error {
	raw, err := json.Marshal(q)
	if err != nil {
		return err
	}
	url := "/admin/v1/" + path
	if c.srv != nil {
		url = c.srv.URL + url
	}
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	// 走真实请求体和认证头。
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	return c.query(req, verify)
}

// send 进程内请求也经完整服务处理器，不额外监听端口。
func (c *dailyHTTP69) send(req *http.Request) (*http.Response, error) {
	if c.handler == nil {
		return c.srv.Client().Do(req)
	}
	w := httptest.NewRecorder()
	c.handler.ServeHTTP(w, req)
	return w.Result(), nil
}

// query 每次关闭响应体，实际限流单独记数。
func (c *dailyHTTP69) query(req *http.Request, verify func(*http.Response) error) error {
	resp, err := c.send(req)
	if err != nil {
		return err
	}
	defer cleanup.Finish(resp.Body.Close)
	if resp.StatusCode == 429 {
		return localdb.ErrLimited69
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s HTTP %d", req.URL.Path, resp.StatusCode)
	}
	return verify(resp)
}

// dailyPage69 只取回本次断言所需的字段。
type dailyPage69 struct {
	Total    int    // 本店人数。
	Snapshot string // 查询依据。
	Items    []struct {
		Key    string            // 不透明行键。
		Fields map[string]string // 可见列。
	} // 本页或单行。
}

// verify 详情的明文工号必须与名册选中行一致。
func (c *dailyHTTP69) verify(resp *http.Response, detail bool) error {
	var p dailyPage69
	if err := json.NewDecoder(resp.Body).Decode(&p); err != nil {
		return err
	}
	if p.Total != 100 || p.Snapshot == "" {
		return fmt.Errorf("名册人数或快照异常 %d", p.Total)
	}
	if detail {
		if len(p.Items) != 1 || p.Items[0].Key != c.key || p.Snapshot != c.snapshot || p.Items[0].Fields["staffNo"] != c.staff {
			return fmt.Errorf("详情与列表不一致")
		}
		return nil
	}
	return c.choose(p)
}

// choose 在当前页选择详情查询对象。
func (c *dailyHTTP69) choose(p dailyPage69) error {
	if len(p.Items) != 20 {
		return fmt.Errorf("名册页数异常 %d", len(p.Items))
	}
	// 选择实际返回的长工号，逐字核对前导零。
	for _, row := range p.Items {
		if staff := row.Fields["staffNo"]; len(staff) == 17 && staff[0] == '0' && row.Key != "" {
			c.staff, c.key, c.snapshot = staff, row.Key, p.Snapshot
			return nil
		}
	}
	return fmt.Errorf("未读到完整长工号")
}
