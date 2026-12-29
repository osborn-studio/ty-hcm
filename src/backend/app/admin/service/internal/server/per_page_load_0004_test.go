//go:build perload

// 人事页面与日名册共用合成万人样本、独立会话及两秒时限。
package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/localdb"
)

// TestPERPage0004Load 仅在显式选择单次诊断或正式窗口时装配。
func TestPERPage0004Load(t *testing.T) {
	mode := os.Getenv("PER_PAGE_MODE")
	if mode != "probe" && mode != "measure" {
		t.Skip("未启用页面容量测量")
	}
	x := startFormalWith0037(t, formalOptions0037{Extend: pageLoadCatalog})
	x.manager0037(t)
	perDirect(t, x.fixture, x.maker.User.UserID, "storeView")
	pageLoadCases(t, x)
	// 诊断用普通新经办账号发起一轮单请求，正式测量使用五十个独立登录。
	clients := pageLoadClients(x, usersDaily69(t, x, "entry", "storeView", "promote", "exit"))
	seedPageLoad(t, x)
	if mode == "probe" {
		clients[1].probePages(t)
		return
	}
	measurePageLoad(t, clients)
}

// measurePageLoad 窗口前只用本人名册选取员工，详情耗时独立记录。
func measurePageLoad(t *testing.T, clients []*pageLoadClient) {
	readers := make([]localdb.PageReader69, len(clients))
	for i, c := range clients {
		ensure(t, c.read(t.Context(), false))
		readers[i] = c.page
	}
	localdb.MeasurePages69(t, pageLoadKinds, readers)
}

// pageLoadCatalog 经办、异动、离职和本店名册沿用各自的正式授权。
func pageLoadCatalog(items []object) []object {
	return photoStoreCatalog63(formalExitCatalog52(reservationCatalog44(items)))
}

// pageLoadCases 同一正式工作分别发起晋升草稿和离职单。
func pageLoadCases(t *testing.T, x *formal0037) {
	job := x.db.Client.HcmPerEmployment.Query().OnlyX(x.ctx)
	m := formalMove78(t, x, job)
	m.term7(t, "promote")
	q := m.action7(1)
	q["kind"], q["target"] = "GRADE", object{"grade": "rank-3"}
	x.reader.call(t, movePath44, q, 200)
	x.prepareExit52(t, job).draft52(t)
	x.reader.call(t, pageDraftPath+"create", pageDraftInput(), 200)
	d := x.register0037(t)
	require.Nil(t, d.PersonID)
	x.approve0037(t, d)
}

// pageLoadClient 只保留本人获授的快照和要查询的未建档姓名。
type pageLoadClient struct {
	*dailyHTTP69        // 复用名册详情与认证。
	name         string // 本次查询的合成姓名。
}

// pageLoadClients 每人按自己的可见范围查一名未建档的合成员工。
func pageLoadClients(x *formal0037, users []*fixture) []*pageLoadClient {
	clients := make([]*pageLoadClient, len(users))
	for i, f := range users {
		clients[i] = &pageLoadClient{&dailyHTTP69{handler: f.http, token: f.token, day: x.day}, fmt.Sprintf("合成候选%d", i+1)}
	}
	return clients
}

// pageLoadKinds 公用标签，姓名单列，不能并入无条件查询。
var pageLoadKinds = []string{"入职", "异动", "离职", "工作台", "员工详情", "入职姓名"}

// probePages 先取本人详情所需快照，逐个测量六条路径。
func (c *pageLoadClient) probePages(t *testing.T) {
	ensure(t, c.read(t.Context(), false))
	for _, kind := range pageLoadKinds {
		start := time.Now()
		ensure(t, c.page(t.Context(), kind))
		elapsed := time.Since(start)
		t.Logf("%s 单次=%s", kind, elapsed)
		require.LessOrEqual(t, elapsed, 2*time.Second)
	}
}

// page 只发送正式页面请求，详情沿用名册选择的行键。
func (c *pageLoadClient) page(ctx context.Context, kind string) error {
	if kind == "员工详情" {
		return c.read(ctx, true)
	}
	q := object{"page": 1, "pageSize": 20}
	path := map[string]string{"入职": pageEntries1, "异动": "enterprise-personnel/moves/list",
		"离职": "enterprise-personnel/exits/list", "工作台": approvalPath + "desk", "入职姓名": pageEntries1}
	// 精确匹配未建档员工的完整姓名。
	if kind == "入职姓名" {
		q["keyword"] = c.name
	}
	return c.request(ctx, path[kind], q, func(resp *http.Response) error {
		return c.verifyPage(resp, kind)
	})
}

// pageLoadReply 只解析容量测量需要的页签件数及当页定位。
type pageLoadReply struct {
	Total    string            // 过滤后总数。
	Counts   map[string]string // 同一可见范围内的各进度。
	Snapshot string            // 授权快照。
	Items    []struct {
		CaseID       string // 原单编号。
		EmployeeName string // 允许展示的姓名。
	} // 当前页。
}

// verifyPage 空页、无效快照或姓名不符均计失败，不回显业务数据。
func (c *pageLoadClient) verifyPage(resp *http.Response, kind string) error {
	var page pageLoadReply
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		return err
	}
	// 拒绝以少量可见单据或缺失某个进度的列表替代全量页面。
	if err := page.checkCounts(kind); err != nil {
		return err
	}
	if page.Snapshot == "" || len(page.Items) == 0 || page.Items[0].CaseID == "" {
		return fmt.Errorf("%s 未读到有效单据", kind)
	}
	if kind == "入职姓名" && (len(page.Items) != 1 || page.Items[0].EmployeeName != c.name) {
		return fmt.Errorf("未建档姓名查询不符")
	}
	return nil
}

// checkCounts 工作台按本人职责分单，姓名筛选仅命中一人。
func (page pageLoadReply) checkCounts(kind string) error {
	want := map[string]string{"入职": "1000", "异动": "500", "离职": "500", "入职姓名": "1"}[kind]
	if want != "" && page.Total != want {
		return fmt.Errorf("%s 返回总数 %s", kind, page.Total)
	}
	if kind != "入职姓名" {
		for tab, count := range page.Counts {
			if count == "0" {
				return fmt.Errorf("%s 缺少进度 %s", kind, tab)
			}
		}
	}
	return nil
}
