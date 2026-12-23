// 交接契约核对：EnterprisePersonnel 的 40 条入口逐条对回各处真实来源与交接文档。
package server_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// perRoutesPrefix 是人员服务在源定义、OpenAPI 与管理端绑定中共同的路径前缀。
const perRoutesPrefix = "/admin/v1/enterprise-personnel/"

// perRoutesTotal 是 EnterprisePersonnel 对浏览器开放的入口总数，增删入口都要先更新契约表。
const perRoutesTotal = 40

// 以下位置均相对项目根，首次执行时主工程按同样的相对目录同步到测试服务器。
const (
	perRoutesProtoFile    = "src/backend/api/protos/admin/service/v1/i_enterprise_personnel.proto"                   // 管理端绑定源定义
	perRoutesOpenAPIFile  = "src/backend/api/openapi/openapi.yaml"                                                   // 真实生成的 OpenAPI
	perRoutesClientFile   = "src/frontend/admin/vue-vben/apps/admin/src/api/generated/hcm/admin/service/v1/index.ts" // 真实生成的管理端客户端
	perRoutesEvidenceFile = "plans/126275/验收/0023-http.json"                                                         // 0023 服务级联验回执
	perRoutesDocFile      = "docs/endpoints/modules/PER-api-and-sequence.md"                                         // 交接文档
)

// perRouteRow 是契约的一行：协议方法、完整路径、RPC 名以及输入与返回消息的短名。
type perRouteRow struct {
	method string // 协议方法
	path   string // 完整路径
	rpc    string // RPC 名
	in     string // 输入消息短名
	out    string // 返回消息短名
}

// TestPERContractRoutes 把 40 条契约逐条对回源定义、Go 描述符、HTTP 注册、OpenAPI、前端客户端、0023 回执和交接文档。
func TestPERContractRoutes(t *testing.T) {
	want := perRoutesContract()
	root := perRoutesRoot(t)
	// 契约表是全部比对的基准：路径必须唯一，总数必须固定。
	if len(perRoutesIndex(want)) != len(want) || len(want) != perRoutesTotal {
		t.Fatalf("契约表共 %d 条或路径重复，预期 %d 条", len(want), perRoutesTotal)
	}
	// 各处来源相互独立，分别成子测试，一次执行就能看到全部差异。
	t.Run("源定义", func(t *testing.T) { perRouteDiff(t, "源定义", want, perRoutesProto(t, root)) })
	t.Run("Go描述符", func(t *testing.T) { perRouteDiff(t, "Go描述符", want, perRoutesDescriptor(t)) })
	t.Run("HTTP注册", func(t *testing.T) { perRouteDiff(t, "HTTP注册", want, perRoutesRegister(t)) })
	t.Run("OpenAPI", func(t *testing.T) { perRouteDiff(t, "OpenAPI", want, perRoutesOpenAPI(t, root)) })
	t.Run("前端客户端", func(t *testing.T) { perRouteDiff(t, "前端客户端", want, perRoutesClient(t, root)) })
	t.Run("0023回执", func(t *testing.T) { perRoutesEvidence(t, root, want) })
	// 交接文档由主工程在红测之后写入，首次执行应只在这一点失败。
	t.Run("交接文档", func(t *testing.T) { perRouteDiff(t, "交接文档", want, perRoutesDoc(t, root)) })
}

// perRoutesRoot 从包目录逐级向上定位项目根：只认相对目录里的源定义文件，不依赖绝对路径。
func perRoutesRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	ensure(t, err)
	// 最多向上找十层，兼容检出层级不同；找不到基准文件即失败。
	for range 10 {
		if _, err := os.Stat(filepath.Join(dir, perRoutesProtoFile)); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	t.Fatalf("从包目录向上未找到 %s", perRoutesProtoFile)
	return ""
}

// perRoutesLines 读取文本文件并按行拆开，统一去掉行尾回车以兼容不同换行符的检出。
func perRoutesLines(t *testing.T, file string) []string {
	t.Helper()
	raw, err := os.ReadFile(file)
	ensure(t, err)
	lines := strings.Split(string(raw), "\n")
	// 逐行去掉行尾回车。
	for i, line := range lines {
		lines[i] = strings.TrimSuffix(line, "\r")
	}
	return lines
}
