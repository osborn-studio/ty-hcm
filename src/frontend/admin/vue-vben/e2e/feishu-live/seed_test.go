// 飞书联调的虚构企业造数。只由 run.sh 的编译映射加载，复用人事页面夹具和预览的补充样本。
package server_test

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// feishuRoot 核对目录标记和库名，只允许往本脚本新建的造数库写入。
func feishuRoot(t *testing.T) string {
	t.Helper()
	root, name := os.Getenv("PER_RUN"), os.Getenv("FEISHU_SEED_DB")
	owner, err := os.ReadFile(filepath.Join(root, ".owner"))
	ensure(t, err)
	u, err := url.Parse(os.Getenv("PLAT_TEST_DSN"))
	ensure(t, err)
	// 共用的测试库和预览库都不能用。
	if !strings.HasPrefix(string(owner), "local.ty-hcm.feishu-live") || !strings.HasPrefix(name, "hrm_feishu_") ||
		u.Hostname() != "127.0.0.1" || u.Path != "/"+name {
		t.Fatal("仅限飞书联调自己新建的造数库")
	}
	return root
}

// TestFeishuSeed 依次准备人事单据、各角色账号和没有激活过的账号，最后导出整库。
func TestFeishuSeed(t *testing.T) {
	root := feishuRoot(t)
	x := browserSeed(t, manualStages)
	// 管理员换过口令，原来的登录已经失效。
	x.token = e2eLogin(t, x.fixture, "operator", os.Getenv("PER_PASSWORD"))
	manualIssuer(t, x)
	manualSamples(t, x)
	feishuNewcomer(t, x, root)
	feishuSecond(t, x)
	manualExport(t, root)
}

// feishuSecond 用正式的用户编辑接口增设另一位系统管理员，供核对「管理员不能互相重置密码」。
func feishuSecond(t *testing.T, x *formal0037) {
	t.Helper()
	const login = "sample_admin"
	id := manualMember(t, x, manualActor{login: login, name: "合成管理员乙", person: login})
	in := editExisting(t, x.fixture, id)
	in["administrator"] = object{"action": "ADD", "until": managerState(t, x.fixture, 0)["gapAt"]}
	x.call(t, editorPath+"/preview", in, 200)
	x.call(t, editorPath+"/apply", in, 200)
}

// feishuNewcomer 只发起入职，不激活账号，供「先激活再绑定」使用。
func feishuNewcomer(t *testing.T, x *formal0037, root string) {
	t.Helper()
	x.person = (formalApplicant0037{Name: "合成待激活员"}).applicant0037(30)
	e := e2eIssue(t, x, e2eMode{mode: "SELF"})
	ensure(t, os.WriteFile(filepath.Join(root, "newcomer"), []byte(e.login), 0600))
}
