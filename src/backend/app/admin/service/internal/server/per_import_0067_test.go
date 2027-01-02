// 最终导入复用原正式流程，只在同一夹具旁路增加 0067 泄露检查。
package server_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/perfile"
)

// TestPER0067FinalImport 不复制业务步骤，逐项运行原有正式流程及原断言。
func TestPER0067FinalImport(t *testing.T) {
	for _, item := range finalImports67() {
		t.Run(item.name, func(t *testing.T) { runImport67(t, item.run) })
	}
}

// finalImportSink67 仅由非并行补跑套件持有，业务测试之外不设置采集回调。
var finalImportSink67 func(*probe67)

// runImport67 在原流程返回或失败时立即扫描，避免 Cleanup 时测试上下文已取消。
func runImport67(t *testing.T, run func(*testing.T)) {
	var probes []*probe67
	previous := finalImportSink67
	finalImportSink67 = func(p *probe67) { probes = append(probes, p) }
	defer func() {
		finalImportSink67 = previous
		finishImports67(t, probes)
	}()
	run(t)
}

// finishImports67 缺夹具或没有实际 HTTP 请求时不得计为通过。
func finishImports67(t *testing.T, probes []*probe67) {
	if len(probes) == 0 {
		t.Error("最终导入未安装扫描器")
	}
	for _, p := range probes {
		if len(p.seen) == 0 {
			t.Error("最终导入没有受扫描的 HTTP 样本")
		}
		p.inspectImport67()
	}
}

// 导航原用例还访问平台菜单；只识别 platform.go 的这一条无变量固定文案。
var platformNavigation67 = regexp.MustCompile(`(?m)^[0-9]{4}/[0-9]{2}/[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2} 【平台-导航查询】请求={}\n`)

// inspectImport67 先扫全流，再把固定平台行与严格人事 JSON 的结构校验分开。
func (p *probe67) inspectImport67() {
	p.scan("完整导入日志", p.logs.String())
	audit := *p
	audit.logs = bytes.Buffer{}
	audit.logs.Write(platformNavigation67.ReplaceAll(p.logs.Bytes(), nil))
	audit.inspect67()
}

// importCase67 保存既有验收入口，不新增另一套流程。
type importCase67 struct {
	name string           // 原测试名称。
	run  func(*testing.T) // 原测试函数。
}

// finalImports67 覆盖上传拒绝、预检下载、分组续办、发单及启用送核采用。
func finalImports67() []importCase67 {
	return append(hireImports67(), openingImports67()...)
}

// hireImports67 沿用上传至开户的原验收步骤。
func hireImports67() []importCase67 {
	return []importCase67{
		{"TestPER0057FormalIntake", TestPER0057FormalIntake},
		{"TestPER0057FormalUploadRejects", TestPER0057FormalUploadRejects},
		{"TestPER0058FormalExpiry", TestPER0058FormalExpiry},
		{"TestPER0058FormalUploadExpiry", TestPER0058FormalUploadExpiry},
		{"TestPER0058FormalReorder", TestPER0058FormalReorder},
		{"TestPER0058FormalRetransmit", TestPER0058FormalRetransmit},
		{"TestPER0058FormalOldTemplate", TestPER0058FormalOldTemplate},
		{"TestPER0058FormalRepair", TestPER0058FormalRepair},
		// 发单后真实激活与独立本人读取沿用原用例。
		{"TestPER0059FormalIssue", TestPER0059FormalIssue},
		{"TestPER0059FormalPersonal", TestPER0059FormalPersonal},
		{"TestPER0059FormalShortage", TestPER0059FormalShortage},
	}
}

// openingImports67 沿用同人多公司核对、补录和原子回滚断言。
func openingImports67() []importCase67 {
	return []importCase67{
		{"TestPER0060FormalGroup", TestPER0060FormalGroup},
		{"TestPER0060FormalSupplement", TestPER0060FormalSupplement},
		{"TestPER0060FormalDuplicate", TestPER0060FormalDuplicate},
		{"TestPER0060FormalFillProfile", TestPER0060FormalFillProfile},
		{"TestPER0060FormalFillCard", TestPER0060FormalFillCard},
		{"TestPER0060FormalFillPay", TestPER0060FormalFillPay},
		{"TestPER0060FormalFillRollback", TestPER0060FormalFillRollback},
	}
}

// observeFinalImport67 只为补跑套件加旁路，不改变原用例的授权和办理流程。
func observeFinalImport67(t *testing.T, x *formal0037) {
	if !strings.HasPrefix(t.Name(), "TestPER0067FinalImport/") {
		return
	}
	p := applicant67(t, x)
	// 对照 openingFile60 的真实合成单元格，不扫描无关随机号码。
	// 证件带字母，才不会碰巧出现在密文的十六进制字符或时间里。
	p.markers["启用证件"], p.markers["启用手机"] = "00ZK007", "13800000001"
	p.markers["启用卡号"] = "000000000001"
	p.watchImport67(x.reader)
	p.watchImport67(x.checker)
	finalImportSink67(p)
}

// watchImport67 平台配置仍走原处理器，仅包住导入和启用业务的原请求。
func (p *probe67) watchImport67(actor *fixture) {
	next := actor.http
	watched := *actor
	p.watch(&watched)
	p.watchFiles67(&watched)
	actor.http = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, intakePath57) && !strings.Contains(r.URL.Path, openingPath60) {
			next.ServeHTTP(w, r)
			return
		}
		watched.http.ServeHTTP(w, r)
		p.importReply67(w.(*httptest.ResponseRecorder))
	})
}

// importReply67 同时检查成功预检、拒绝、回执及实际下载解包后的错误表。
func (p *probe67) importReply67(out *httptest.ResponseRecorder) {
	p.scan("导入响应和追踪", out.Body.String())
	var response struct {
		Content string `json:"content"` // 受控工作簿，不以压缩字节代替扫描。
	}
	ensure(p.t, json.Unmarshal(out.Body.Bytes(), &response))
	if response.Content == "" {
		return
	}
	raw, err := base64.StdEncoding.DecodeString(response.Content)
	ensure(p.t, err)
	defer clear(raw)
	sheets, err := perfile.ReadWorkbook(raw)
	ensure(p.t, err)
	p.scan("解包错误报告或模板", fmt.Sprint(sheets))
}
