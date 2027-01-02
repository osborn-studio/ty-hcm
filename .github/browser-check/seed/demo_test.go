//go:build uxacceptance

// 非人事浏览器测试的样本环境。一次性空库造数后只在本机回环端口服务，收到停止文件即退出。
package localdb

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/accounts"
	"go-wind-admin/app/admin/service/internal/adminchange"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/server"
	"go-wind-admin/app/admin/service/internal/service"
)

// kv 是 JSON 对象的简写。
type kv = map[string]any

// otherRun 一次运行共用的数据库、服务和各步之间的换版动作。
type otherRun struct {
	t    *testing.T        // 本次用例
	db   *Database         // 一次性模式
	svc  *service.Platform // 已装配的平台服务
	dir  string            // 脚本的本次目录，用来交换标记文件
	next map[int]func()    // 第几步开始前要换的核准来源
	vars kv                // 交给测试进程的非敏感变量
}

// TestOtherDemo 按场景造数并保持服务，场景名由脚本给出。
func TestOtherDemo(t *testing.T) {
	d, err := OpenTest(t.Context(), os.Getenv("PLAT_TEST_DSN"))
	checkFixture(t, err)
	t.Cleanup(d.Close)
	checkFixture(t, d.Prepare(t.Context()))
	x := &otherRun{t: t, db: d, dir: os.Getenv("OTHER_RUN"), next: map[int]func(){}, vars: kv{}}
	scene := os.Getenv("OTHER_SCENE")
	// 空白企业和演示企业的基础数据不同，二选一。
	if build, ok := blankScenes[scene]; ok {
		build(x)
	} else {
		seedBrowser(t, d, os.Getenv("UX_SAMPLE_PASSWORD"))
		x.assemble(directory.BooksMode)
		x.vars["PLAT_ADMIN"] = "demo_admin"
		build := demoScenes[scene]
		if build == nil {
			t.Fatal("没有这个场景", scene)
		}
		build(x)
	}
	x.hold()
}

// assemble 与正式服务使用同一装配方式，只替换传输密钥。
func (x *otherRun) assemble(mode directory.Mode) {
	db := x.db.Client
	auth := identity.New(db, os.Getenv("VITE_AES_KEY"))
	rs := roles.New(db)
	m := service.Management{Allocations: allocation.New(db, rs), Authority: adminchange.New(rs)}
	if mode != directory.LegacyMode {
		m.Directory = directory.NewWithMode(db, auth, mode)
	}
	x.svc = service.NewPlatform(auth, rs, accounts.New(rs, auth), m)
	x.svc.Database = db
}

// publish 把核准资料写成私有文件，并让对应变量指向它。
func (x *otherRun) publish(name string, body any) string {
	raw, err := json.Marshal(body)
	checkFixture(x.t, err)
	file := filepath.Join(x.dir, name+".json")
	checkFixture(x.t, os.WriteFile(file, raw, 0600))
	x.t.Setenv(name, file)
	return file
}

// hold 在指定端口服务，按步骤换核准来源，停止文件出现后正常收尾。
func (x *otherRun) hold() {
	l, err := net.Listen("tcp", "127.0.0.1:"+os.Getenv("PLAT_DIRECTORY_PORT"))
	checkFixture(x.t, err)
	h := httptest.NewUnstartedServer(server.NewHTTP(x.svc))
	checkFixture(x.t, h.Listener.Close())
	h.Listener = l
	h.Start()
	defer h.Close()
	x.mark("vars", x.lines())
	x.mark("ready", "ok")
	// 最长保留两小时，避免脚本异常退出后遗留进程。
	for end := time.Now().Add(2 * time.Hour); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if x.seen("stop") {
			return
		}
		x.step()
	}
}

// lines 变量只含编号和登录名，口令由脚本自己持有。
func (x *otherRun) lines() string {
	out := ""
	for k, v := range x.vars {
		out += fmt.Sprintf("%s='%v'\n", k, v)
	}
	return out
}

// step 脚本放下开始标记后换资料，完成再回一个标记。
func (x *otherRun) step() {
	for n, act := range x.next {
		if x.seen(fmt.Sprintf("go-%d", n)) {
			delete(x.next, n)
			act()
			x.mark(fmt.Sprintf("done-%d", n), "ok")
		}
	}
}

// seen 判断标记文件是否出现。
func (x *otherRun) seen(name string) bool {
	_, err := os.Stat(filepath.Join(x.dir, name))
	return err == nil
}

// mark 写标记文件。
func (x *otherRun) mark(name, text string) {
	checkFixture(x.t, os.WriteFile(filepath.Join(x.dir, name), []byte(text), 0600))
}
