// 用真实生成的 OpenAPI 逐条核对人员入口的协议方法、未登录、无权和非法请求。
package server_test

import (
	// 标准库负责定位、读取并解析真实生成的 OpenAPI。
	"bufio"
	"encoding/json"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	// 回环请求沿用标准网络库。
	"net/http"
	"net/http/httptest"

	// 关闭响应体沿用项目工具；导入模板版本直接引用真实常量。
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/server"
)

// acceptanceRoot 是人员服务在 OpenAPI 与管理端绑定中共同的路径前缀。
const acceptanceRoot = "/admin/v1/enterprise-personnel/"

// 探针的固定输入与会话类别都不含敏感内容，令牌只保存在客户端内。
const (
	acceptanceOverride    = "?tenantId=9"             // 身份覆盖探针使用的查询串
	acceptanceBroken      = `{"a":`                   // 无法解析的损坏正文
	acceptanceAmbiguous   = "AMBIGUOUS"               // 同一路径声明了多个协议方法
	acceptanceForgedToken = "acceptance-forged-token" // 不对应任何真实会话的固定乱串
	acceptanceForged      = "forged"                  // 会话类别：伪造令牌
	acceptanceValid       = "valid"                   // 会话类别：经真实登录取得的独立会话
)

// 结果类别把解析错误与真实拒绝严格分开，只有真实拒绝和隐藏才算访问被拒。
const (
	acceptanceKindLogin  = "认证拒绝"  // 401 SESSION_INVALID
	acceptanceKindDenied = "授权拒绝"  // 403 PER_FORBIDDEN
	acceptanceKindHidden = "隐藏单据"  // 404 PER_NOT_FOUND
	acceptanceKindParsed = "解析错误"  // 400，入参或正文解析失败，不计作拒绝
	acceptanceKindEmpty  = "允许空结果" // 200，管理资格或本人投影，不含业务数据
	acceptanceKindOther  = "其他"    // 预期之外的响应
)

// 以下合成正文只用于通过各入口的入参校验，标识均不存在，不含真实人员资料。
const (
	acceptanceDay      = "2026-01-01"                                               // 观察日、生效日和离职日
	acceptanceMonth    = "2026-01"                                                  // 工资月
	acceptanceEmpty    = "{}"                                                       // 没有必填项的消息
	acceptanceSource   = `"objectId":"a","sourceKey":"row-a","sourceVersion":"1"`   // 规范来源三项
	acceptanceRevision = `,"revisionId":"1","revisionNo":"1","expectedVersion":"1"` // 草稿定位三项
)

// 查重、草稿和材料路径的规范正文。
const (
	acceptanceMatch    = `{` + acceptanceSource + `}`
	acceptancePending  = `{` + acceptanceSource + `,"traceId":"t"}`
	acceptanceCreate   = `{` + acceptanceSource + `,"origin":"MANUAL","requestId":"r"}`
	acceptanceRead     = `{` + acceptanceSource + acceptanceRevision + `}`
	acceptanceSave     = `{` + acceptanceSource + acceptanceRevision + `,"requestId":"r","updateMask":"name","data":{}}`
	acceptanceVoid     = `{` + acceptanceSource + acceptanceRevision + `,"requestId":"r","confirm":true}`
	acceptanceUpload   = `{"target":{` + acceptanceSource + acceptanceRevision + `,"requestId":"r"},"content":"eA=="}`
	acceptanceDownload = `{"target":{` + acceptanceSource + acceptanceRevision + `},"material":{}}`
)

// 异动、审批和导入路径的规范正文，模板版本引用真实常量。
const (
	acceptanceTermHead   = `{` + acceptanceSource + `,"effectiveOn":"` + acceptanceDay + `","axis":"`
	acceptanceTerm       = acceptanceTermHead + `STATUS","requestId":"r"}`
	acceptanceResolution = acceptanceTermHead + `RESOLUTION","requestId":"r"}`
	acceptanceSecondment = acceptanceTermHead + `SECONDMENT","requestId":"r"}`
	acceptanceTransfer   = `{` + acceptanceSource + `,"effectiveOn":"` + acceptanceDay + `","requestId":"r"}`
	acceptanceExit       = `{` + acceptanceSource + `,"lastDay":"` + acceptanceDay + `","requestId":"r"}`
	acceptancePreview    = `{"action":"APPROVE","caseId":"999999","revisionNo":"1","expectedVersion":"1"}`
	acceptanceChange     = `{"action":"APPROVE","caseId":"999999","revisionNo":"1","expectedVersion":"1","requestId":"r","proof":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}`
	acceptanceImport     = `{"objectId":"a","tab":"人员","format":"xlsx","version":"` + perfile.Version + `","mode":"CREATE","source":"staff","first":"` + acceptanceDay + `","last":"` + acceptanceDay + `","requestId":"r"}`
)

// 名册、工资预览和导出路径的规范正文。
const (
	acceptanceRoster  = `{"day":"` + acceptanceDay + `"}`
	acceptanceDetail  = `{"query":{"day":"` + acceptanceDay + `"}}`
	acceptanceNote    = `{"requestId":"r","target":{"query":{"day":"` + acceptanceDay + `"}}}`
	acceptancePayroll = `{"month":"` + acceptanceMonth + `","company":"co1","bookId":"1","payGroup":"pay1"}`
)

// acceptanceErrorKeys 是统一错误对象允许出现的字段，4xx 响应不得夹带其他业务字段。
var acceptanceErrorKeys = []string{"code", "reason", "message", "metadata"}

// acceptanceRoute 是真实生成 OpenAPI 中人员服务的一条路径及其协议方法。
type acceptanceRoute struct {
	method string // OpenAPI 声明的协议方法
	path   string // 完整路径
	name   string // 去掉服务前缀后的路径，用作子测试名和预期表的键
}

// acceptanceSpec 是单条路由通过入参校验的最小规范请求，以及无业务授权时应得的结果。
type acceptanceSpec struct {
	body   string // 规范正文；能力查询为空
	want   int    // 状态码
	reason string // 对外稳定业务原因；成功时为空
	kind   string // 结果类别，用于区分解析错误与真实拒绝
}

// acceptanceProbe 描述一次回环请求，只记录会话类别而不记录令牌内容。
type acceptanceProbe struct {
	method  string // 本次使用的协议方法
	path    string // 完整路径，可带查询串
	body    string // 原始正文，空串表示不带正文
	session string // 会话类别：空串表示不带会话
}

// acceptanceReply 是回环响应的可核对部分，原始正文只用于泄露核对，不得写入日志。
type acceptanceReply struct {
	status int    // HTTP 状态码
	reason string // 对外稳定业务原因，非 JSON 响应为空
	cache  string // Cache-Control 响应头
	raw    string // 原始正文
	body   object // 已解析的 JSON 对象，非 JSON 响应为空
}

// acceptanceClient 只保存服务地址和独立会话，可对任意真实 http.Handler 复用。
type acceptanceClient struct {
	url   string // httptest 默认回环地址
	token string // 经真实登录取得的独立会话
}

// acceptanceEnv 汇总一次验收所需的真实选账夹具、回环客户端和预期表。
type acceptanceEnv struct {
	client acceptanceClient          // 回环客户端与独立会话
	specs  map[string]acceptanceSpec // 各路径的规范请求与无权结果
}

// acceptanceOf 组装一条预期：规范正文、状态、业务原因和类别。
func acceptanceOf(body string, want int, reason, kind string) acceptanceSpec {
	return acceptanceSpec{body: body, want: want, reason: reason, kind: kind}
}

// acceptanceDeny 规范请求通过入参校验后必须到达授权并被真实拒绝。
func acceptanceDeny(body string) acceptanceSpec {
	return acceptanceOf(body, http.StatusForbidden, "PER_FORBIDDEN", acceptanceKindDenied)
}

// acceptanceHide 无权单据不得回显是否存在，只能按未找到处理。
func acceptanceHide(body string) acceptanceSpec {
	return acceptanceOf(body, http.StatusNotFound, "PER_NOT_FOUND", acceptanceKindHidden)
}

// acceptanceInvalid 该入口的入参校验先于授权，结果只计作解析错误而非拒绝。
func acceptanceInvalid(body string) acceptanceSpec {
	return acceptanceOf(body, http.StatusBadRequest, "PER_INVALID", acceptanceKindParsed)
}

// acceptanceLoginExpect 是未登录、伪造令牌和失效会话的统一预期。
func acceptanceLoginExpect() acceptanceSpec {
	return acceptanceOf("", http.StatusUnauthorized, "SESSION_INVALID", acceptanceKindLogin)
}

// acceptanceImportSpecs 列出 8 条导入路径的规范请求及无业务授权时的结果。
func acceptanceImportSpecs() map[string]acceptanceSpec {
	return map[string]acceptanceSpec{
		"imports/history/publish": acceptanceInvalid(acceptanceEmpty),
		"imports/groups":          acceptanceDeny(acceptanceEmpty),
		"imports/select":          acceptanceDeny(`{"batch":{},"keys":["k"]}`),
		"imports/confirm":         acceptanceDeny(`{"batch":{},"commandId":"c"}`),
		// 模板下载与预检受理先核对当前选账和自然人授权。
		"imports/template": acceptanceDeny(acceptanceEmpty),
		"imports/upload":   acceptanceDeny(acceptanceImport),
		"imports/progress": acceptanceDeny(acceptanceEmpty),
		"imports/report":   acceptanceDeny(acceptanceEmpty),
	}
}

// acceptanceApprovalSpecs 列出 5 条审批路径：规则和工作台对管理资格开放，单据对无权者隐藏。
func acceptanceApprovalSpecs() map[string]acceptanceSpec {
	return map[string]acceptanceSpec{
		"approvals/rules":   {body: acceptanceEmpty, want: http.StatusOK, kind: acceptanceKindEmpty},
		"approvals/desk":    {body: acceptanceEmpty, want: http.StatusOK, kind: acceptanceKindEmpty},
		"approvals/publish": acceptanceInvalid(acceptanceEmpty),
		// 单据不存在或无权时统一按未找到处理，不回显是否存在。
		"approvals/preview": acceptanceHide(acceptancePreview),
		"approvals/change":  acceptanceHide(acceptanceChange),
	}
}

// acceptanceChangeSpecs 列出 10 条异动路径：新建先授权，发布类由入参校验先行拒绝。
func acceptanceChangeSpecs() map[string]acceptanceSpec {
	return map[string]acceptanceSpec{
		"terms/create":        acceptanceDeny(acceptanceTerm),
		"terms/publish":       acceptanceInvalid(acceptanceEmpty),
		"resolutions/create":  acceptanceDeny(acceptanceResolution),
		"resolutions/publish": acceptanceInvalid(acceptanceEmpty),
		"exits/create":        acceptanceDeny(acceptanceExit),
		"exits/publish":       acceptanceInvalid(acceptanceEmpty),
		// 借调与调动同样先核对门店和自然人授权。
		"secondments/create":  acceptanceDeny(acceptanceSecondment),
		"secondments/publish": acceptanceInvalid(acceptanceEmpty),
		"transfers/create":    acceptanceDeny(acceptanceTransfer),
		"transfers/publish":   acceptanceInvalid(acceptanceEmpty),
	}
}

// acceptanceRecordSpecs 列出 9 条名册、工资预览、导出和查重路径，均在授权处被拒。
func acceptanceRecordSpecs() map[string]acceptanceSpec {
	return map[string]acceptanceSpec{
		"roster/list":      acceptanceDeny(acceptanceRoster),
		"roster/detail":    acceptanceDeny(acceptanceDetail),
		"roster/note":      acceptanceDeny(acceptanceNote),
		"payroll/preview":  acceptanceDeny(acceptancePayroll),
		"exports/create":   acceptanceDeny(`{"requestId":"r","kind":"EXPORT","roster":{"snapshot":"s"}}`),
		"exports/progress": acceptanceDeny(`{"requestId":"r"}`),
		// 导出下载先重取当前自然人绑定，再核对原受理。
		"exports/download": acceptanceDeny(`{"requestId":"r","batchId":"1","version":"v","digest":"d"}`),
		"match":            acceptanceDeny(acceptanceMatch),
		"pending":          acceptanceDeny(acceptancePending),
	}
}

// acceptanceDraftSpecs 列出原服务的 7 条草稿路径，正文均只含各动作允许的字段。
func acceptanceDraftSpecs() map[string]acceptanceSpec {
	return map[string]acceptanceSpec{
		"drafts/create":   acceptanceDeny(acceptanceCreate),
		"drafts/save":     acceptanceDeny(acceptanceSave),
		"drafts/read":     acceptanceDeny(acceptanceRead),
		"drafts/preview":  acceptanceDeny(acceptanceRead),
		"drafts/void":     acceptanceDeny(acceptanceVoid),
		"drafts/upload":   acceptanceDeny(acceptanceUpload),
		"drafts/download": acceptanceDeny(acceptanceDownload),
	}
}

// acceptanceNameSpecs 未被派到任务的管理账号只能看空列表，不能读取任务、核看原件或提交结论。
func acceptanceNameSpecs() map[string]acceptanceSpec {
	const target = `"reviewId":"999999","candidateId":"1"`
	return map[string]acceptanceSpec{
		"names/tasks":    {body: acceptanceEmpty, want: http.StatusOK, kind: acceptanceKindEmpty},
		"names/task":     acceptanceDeny(`{"reviewId":"999999"}`),
		"names/original": acceptanceDeny(`{` + target + `,"assetId":"1"}`),
		"names/decide":   acceptanceDeny(`{` + target + `,"expected":"1","generation":1,"verdict":"DIFFERENT","reason":"当面核对确属异人","requestId":"name-test"}`),
	}
}

// acceptanceBaseSpecs 只包含 EnterprisePersonnel 的 40 条契约，不混入共享前缀的其他服务。
func acceptanceBaseSpecs() map[string]acceptanceSpec {
	parts := []map[string]acceptanceSpec{acceptanceImportSpecs(), acceptanceApprovalSpecs(), acceptanceChangeSpecs(),
		acceptanceRecordSpecs(), acceptanceDraftSpecs()}
	// 能力查询是唯一的 GET 路径，无业务授权时同样被拒。
	all := map[string]acceptanceSpec{"capabilities": acceptanceDeny("")}
	// 各主题清单分别维护，这里只做合并。
	for _, part := range parts {
		maps.Copy(all, part)
	}
	return all
}

// acceptanceIssue 是发单和原册证明共用的同一份合成入职安排。
const acceptanceIssue = `{"registration":"reg-test","login":"applicant","name":"合成员工","mode":"SELF","requestId":"issue-test","confirmed":true,` + acceptanceTerms + `}`

// acceptanceTerms 发单和修改安排采用相同的规范用工字段。
const acceptanceTerms = `"terms":{"company":"co1","store":"4001","position":"post1","start":"2026-01-01","employment":"FULL_TIME","noProbation":true,"payGroup":"pay2","amount":"6300","seat":"COUNT"}`

// acceptanceOwnershipSpecs 误开纠错及原号核准使用不存在的单据，不能取得原件或办理结果。
func acceptanceOwnershipSpecs() map[string]acceptanceSpec {
	const target = `{"revisionId":"999999","expectedVersion":"1"`
	const prepare = `{"issue":` + acceptanceIssue + `,"company":"co1","store":"4001","formerName":"合成员工","number":"0009",` +
		`"from":"2021-01-01","until":"2022-01-01","note":"核对本人原件","requestId":"old-test","extension":"png","size":"1",` +
		`"digest":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}`
	return map[string]acceptanceSpec{
		"drafts/ownership":  acceptanceHide(`{"action":"READ","caseId":"999999"}`),
		"old-staff/prepare": acceptanceDeny(prepare),
		"old-staff/tasks":   acceptanceDeny(`{"page":1,"pageSize":20}`),
		"old-staff/upload":  acceptanceDeny(target + `,"phase":"BEGIN"}`),
		"old-staff/view":    acceptanceDeny(target + `}`),
		"old-staff/shown":   acceptanceDeny(target + `,"readKey":"read-test"}`),
		"old-staff/decide":  acceptanceDeny(target + `,"requestId":"decide-test","decision":"RETURN"}`),
	}
}

// acceptanceSpecs 对照同一路径前缀下的原契约、发单、同名核实和两组新增办理入口。
func acceptanceSpecs() map[string]acceptanceSpec {
	all := acceptanceBaseSpecs()
	all["drafts/issue"] = acceptanceDeny(acceptanceIssue)
	maps.Copy(all, acceptanceNameSpecs())
	maps.Copy(all, acceptanceOwnershipSpecs())
	maps.Copy(all, acceptanceMovementSpecs())
	maps.Copy(all, acceptancePageSpecs())
	// 未获任何人事授权时，件数与列表必须同为空。
	for _, key := range []string{"entries/list", "moves/list", "exits/list"} {
		all[key] = acceptanceOf(acceptanceEmpty, http.StatusOK, "", acceptanceKindEmpty)
	}
	return all
}

// acceptanceOpenAPI 从包目录逐级向上定位真实生成的 OpenAPI，找不到时直接失败。
func acceptanceOpenAPI(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	ensure(t, err)
	// 向上最多找八层，兼容独立实例不同的检出层级。
	for range 8 {
		file := filepath.Join(dir, "api", "openapi", "openapi.yaml")
		if _, err := os.Stat(file); err == nil {
			return file
		}
		dir = filepath.Dir(dir)
	}
	t.Fatal("未找到真实生成的 OpenAPI")
	return ""
}

// acceptanceRoutes 读取真实 OpenAPI 中的人员路径，并核对数量与协议方法同预期表一致。
func acceptanceRoutes(t *testing.T, specs map[string]acceptanceSpec) []acceptanceRoute {
	t.Helper()
	file, err := os.Open(acceptanceOpenAPI(t))
	ensure(t, err)
	defer cleanup.Finish(file.Close)
	routes := acceptanceScan(bufio.NewScanner(file))
	// 路径数量必须与预期表和验收口径完全一致，新增或删除入口都要先更新预期。
	if len(routes) != len(specs) || len(routes) != 72 {
		t.Fatalf("OpenAPI 人员路径 %d 条，预期 %d 条", len(routes), len(specs))
	}
	acceptanceBound(t, routes, specs)
	return routes
}

// acceptanceBound 逐条核对每条路径都在预期表内，且协议方法符合验收口径。
func acceptanceBound(t *testing.T, routes []acceptanceRoute, specs map[string]acceptanceSpec) {
	t.Helper()
	// 逐条比对预期表，不做整体抽样。
	for _, r := range routes {
		_, ok := specs[r.name]
		// 缺少预期或方法异常的路径不得跳过，必须逐条暴露。
		if !ok || r.method != acceptanceMethod(r.name) {
			t.Fatalf("%s %s 缺少预期或协议方法不符", r.method, r.path)
		}
	}
}

// acceptanceMethod 给出验收口径中的协议方法：只有能力查询是 GET。
func acceptanceMethod(name string) string {
	// 能力查询只读，不接收正文。
	if name == "capabilities" {
		return http.MethodGet
	}
	return http.MethodPost
}

// acceptanceReader 保存扫描状态：已收集的路径以及最近路径是否属于人员服务。
type acceptanceReader struct {
	routes []acceptanceRoute // 已收集的人员路径
	open   bool              // 最近一条路径是否属于人员服务
}

// step 处理一行 OpenAPI 文本。
func (x *acceptanceReader) step(line string) {
	// 路径行决定记录状态：人员路径开启并追加，其他路径关闭。
	if r, path, mine := acceptancePath(line); path {
		x.open = mine
		if mine {
			x.routes = append(x.routes, r)
		}
		return
	}
	// 只在人员路径开启时记录其下的协议方法。
	if x.open {
		last := len(x.routes) - 1
		x.routes[last].method, _ = acceptanceVerb(line, x.routes[last].method)
	}
}

// acceptancePath 识别 paths 下恰好四个空格缩进的路径行，并区分是否为人员服务路径。
func acceptancePath(line string) (route acceptanceRoute, path, mine bool) {
	// 五个及以上空格缩进的是方法或属性行，不是路径行。
	if !strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "     ") {
		return route, false, false
	}
	route.path = strings.TrimSuffix(strings.TrimPrefix(line, "    "), ":")
	// 路径末段用作子测试名，并与预期表的键一致。
	route.name = strings.TrimPrefix(route.path, acceptanceRoot)
	return route, true, strings.HasPrefix(route.path, acceptanceRoot)
}

// acceptanceVerb 识别恰好八个空格缩进的协议方法行，同一路径出现第二个方法时标记为不唯一。
func acceptanceVerb(line, current string) (string, bool) {
	// 更深缩进的是属性行，不参与方法识别。
	if !strings.HasPrefix(line, "        ") || strings.HasPrefix(line, "         ") {
		return current, false
	}
	verb := strings.ToUpper(strings.TrimSuffix(strings.TrimSpace(line), ":"))
	// 每条人员路径只应声明一个协议方法。
	if current != "" && current != verb {
		return acceptanceAmbiguous, true
	}
	return verb, true
}

// acceptanceScan 逐行读取 OpenAPI 文本，只保留人员服务路径及其协议方法。
func acceptanceScan(lines *bufio.Scanner) []acceptanceRoute {
	var x acceptanceReader
	for lines.Scan() {
		// 统一去掉行尾回车，兼容不同换行符的检出。
		x.step(strings.TrimSuffix(lines.Text(), "\r"))
	}
	return x.routes
}

// acceptanceLoopback 在默认回环端口启动真实处理器，测试结束时关闭。
func acceptanceLoopback(t *testing.T, handler http.Handler, token string) acceptanceClient {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return acceptanceClient{url: srv.URL, token: token}
}

// acceptanceAuthorize 按会话类别设置请求头，令牌内容不进入任何日志。
func acceptanceAuthorize(req *http.Request, session, token string) {
	switch session {
	// 有效会话来自独立登录，伪造会话使用固定乱串。
	case acceptanceValid:
		req.Header.Set("Authorization", "Bearer "+token)
	case acceptanceForged:
		req.Header.Set("Authorization", "Bearer "+acceptanceForgedToken)
	}
}

// acceptanceParse 只在响应是 JSON 对象时读取业务原因，纯文本响应保持为空。
func acceptanceParse(reply *acceptanceReply) {
	// 无法解析为 JSON 对象的响应（如路由未找到的纯文本）不参与原因核对。
	if json.Unmarshal([]byte(reply.raw), &reply.body) != nil {
		reply.body = nil
	}
	reply.reason, _ = reply.body["reason"].(string)
}

// acceptanceErrorOnly 核对 4xx 的 JSON 响应只带错误字段，不得夹带业务数据。
func acceptanceErrorOnly(t *testing.T, p acceptanceProbe, r acceptanceReply) {
	t.Helper()
	// 非 JSON 或非错误响应不在此核对。
	if r.status < 400 || r.body == nil {
		return
	}
	// 逐个字段核对，出现任何业务字段都视为泄露。
	for key := range r.body {
		// 只允许统一错误对象的四个字段。
		if !slices.Contains(acceptanceErrorKeys, key) {
			t.Fatalf("%s %s 错误响应夹带字段 %s", p.method, p.path, key)
		}
	}
}

// acceptanceSafe 核对响应不缓存、不回显会话、不带敏感标记，错误响应只含错误字段。
func acceptanceSafe(t *testing.T, token string, p acceptanceProbe, r acceptanceReply) {
	t.Helper()
	// 服务产生的 JSON 响应必须禁止缓存。
	if r.body != nil && r.cache != "no-store" {
		t.Fatalf("%s %s 响应未禁止缓存", p.method, p.path)
	}
	perContractSafeBody(t, r.raw)
	// 任何响应都不得回显会话令牌。
	if token != "" && strings.Contains(r.raw, token) {
		t.Fatalf("%s %s 响应回显会话", p.method, p.path)
	}
	acceptanceErrorOnly(t, p, r)
}

// acceptanceRequest 按探针构造回环请求，只有携带正文时才声明 JSON 类型。
func acceptanceRequest(t *testing.T, c acceptanceClient, p acceptanceProbe) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), p.method, c.url+p.path, strings.NewReader(p.body))
	ensure(t, err)
	acceptanceAuthorize(req, p.session, c.token)
	// 空正文表示不带请求体。
	if p.body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

// send 通过回环端口发出一次真实 HTTP 请求，响应先经泄露核对再交回断言。
func (c acceptanceClient) send(t *testing.T, p acceptanceProbe) acceptanceReply {
	t.Helper()
	// 发出请求并读完响应，任何一步失败都只报告错误而不回显请求。
	res, err := http.DefaultClient.Do(acceptanceRequest(t, c, p))
	ensure(t, err)
	defer cleanup.Finish(res.Body.Close)
	raw, err := io.ReadAll(res.Body)
	ensure(t, err)
	reply := acceptanceReply{status: res.StatusCode, cache: res.Header.Get("Cache-Control"), raw: string(raw)}
	acceptanceParse(&reply)
	acceptanceSafe(t, c.token, p, reply)
	return reply
}

// acceptanceClass 按状态和业务原因归类，解析错误与真实拒绝严格分开。
func acceptanceClass(r acceptanceReply) string {
	switch {
	// 入参或正文解析失败只得到 400，不能据此认定访问被拒。
	case r.status == http.StatusBadRequest && (r.reason == "PER_INVALID" || r.reason == "CODEC"):
		return acceptanceKindParsed
	case r.status == http.StatusUnauthorized && r.reason == "SESSION_INVALID":
		return acceptanceKindLogin
	case r.status == http.StatusForbidden && r.reason == "PER_FORBIDDEN":
		return acceptanceKindDenied
	// 隐藏单据和允许空结果同样只认规范约定的状态与原因。
	case r.status == http.StatusNotFound && r.reason == "PER_NOT_FOUND":
		return acceptanceKindHidden
	case r.status == http.StatusOK:
		return acceptanceKindEmpty
	}
	return acceptanceKindOther
}

// acceptanceWant 记录方法、路径、状态和类别后，严格比对预期的状态与业务原因。
func acceptanceWant(t *testing.T, p acceptanceProbe, got acceptanceReply, want acceptanceSpec) {
	t.Helper()
	// 日志只有方法、路径、状态和类别，不含正文和会话。
	t.Logf("%s %s -> %d %s［%s］", p.method, p.path, got.status, got.reason, acceptanceClass(got))
	// 状态或原因任一不符即失败，消息同时给出期望与实际的类别。
	if got.status != want.want || got.reason != want.reason {
		t.Fatalf("%s %s 期望 %d %s（%s），实际 %d %s（%s）", p.method, p.path, want.want, want.reason, want.kind, got.status, got.reason, acceptanceClass(got))
	}
}

// acceptanceOther 给出与声明方法不同的探针方法：POST 路径改用 GET，GET 路径改用 POST。
func acceptanceOther(method string) string {
	// 只有能力查询声明为 GET。
	if method == http.MethodPost {
		return http.MethodGet
	}
	return http.MethodPost
}

// checkAcceptanceEmpty 核对允许的 200 只能是空投影，不得携带条目、规则或文件内容。
func checkAcceptanceEmpty(t *testing.T, p acceptanceProbe, got acceptanceReply) {
	t.Helper()
	// 列表类字段可以省略或为空，出现任何条目都视为泄露。
	for _, key := range []string{"items", "rules", "groups", "rows"} {
		if value, ok := got.body[key]; ok && sizeOf(value) != 0 {
			t.Fatalf("%s %s 无业务授权却返回 %s", p.method, p.path, key)
		}
	}
	// 文件内容同样不得出现。
	if _, ok := got.body["content"]; ok {
		t.Fatalf("%s %s 无业务授权却返回文件", p.method, p.path)
	}
}

// checkAcceptanceProtocol 核对声明的协议方法由服务处理，未声明的方法不得绑定。
func checkAcceptanceProtocol(t *testing.T, c acceptanceClient, r acceptanceRoute, s acceptanceSpec) {
	t.Helper()
	declared := acceptanceProbe{method: r.method, path: r.path, body: s.body}
	// 未登录的规范请求由服务以认证拒绝处理，证明声明的方法已在管理端绑定。
	acceptanceWant(t, declared, c.send(t, declared), acceptanceLoginExpect())
	// 换成未声明的协议方法后不得进入人员服务。
	other := acceptanceProbe{method: acceptanceOther(r.method), path: r.path}
	if got := c.send(t, other); got.status != http.StatusNotFound && got.status != http.StatusMethodNotAllowed {
		t.Fatalf("%s %s 未声明的方法应未绑定，实际 %d", other.method, other.path, got.status)
	}
}

// checkAcceptanceForged 核对伪造令牌与完全不带会话一样，只能得到真实的认证拒绝。
func checkAcceptanceForged(t *testing.T, c acceptanceClient, r acceptanceRoute, s acceptanceSpec) {
	t.Helper()
	p := acceptanceProbe{method: r.method, path: r.path, body: s.body, session: acceptanceForged}
	acceptanceWant(t, p, c.send(t, p), acceptanceLoginExpect())
}

// checkAcceptanceUngranted 核对有合法选账但无业务授权的会话按规范被拒，或只得到空结果。
func checkAcceptanceUngranted(t *testing.T, c acceptanceClient, r acceptanceRoute, s acceptanceSpec) {
	t.Helper()
	p := acceptanceProbe{method: r.method, path: r.path, body: s.body, session: acceptanceValid}
	got := c.send(t, p)
	acceptanceWant(t, p, got, s)
	// 允许的 200 只能是空投影。
	if s.kind == acceptanceKindEmpty {
		checkAcceptanceEmpty(t, p, got)
	}
}

// checkAcceptanceIllegal 核对身份覆盖和损坏正文都是非法请求，只能得到解析错误。
func checkAcceptanceIllegal(t *testing.T, c acceptanceClient, r acceptanceRoute, s acceptanceSpec) {
	t.Helper()
	// 合法正文附带身份覆盖查询串时，严格正文核对必须先行拒绝。
	override := acceptanceProbe{method: r.method, path: r.path + acceptanceOverride, body: s.body, session: acceptanceValid}
	acceptanceWant(t, override, c.send(t, override), acceptanceInvalid(""))
	// 能力查询不绑定正文，损坏正文只对 POST 路径核对。
	if r.method == http.MethodPost {
		broken := acceptanceProbe{method: r.method, path: r.path, body: acceptanceBroken, session: acceptanceValid}
		acceptanceWant(t, broken, c.send(t, broken), acceptanceOf("", http.StatusBadRequest, "CODEC", acceptanceKindParsed))
	}
}

// checkAcceptanceUndocumented 核对 OpenAPI 之外的人员路径不得在管理端绑定。
func checkAcceptanceUndocumented(t *testing.T, c acceptanceClient) {
	t.Helper()
	// 未公布的路径分别用两种方法探测，都只能是路由未找到。
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		p := acceptanceProbe{method: method, path: acceptanceRoot + "undocumented"}
		if got := c.send(t, p); got.status != http.StatusNotFound {
			t.Fatalf("%s 未公布路径实际 %d", method, got.status)
		}
	}
}

// checkAcceptanceRoute 对单条路由依次发出协议方法、未登录、无权和非法请求探针。
func checkAcceptanceRoute(t *testing.T, c acceptanceClient, r acceptanceRoute, s acceptanceSpec) {
	t.Helper()
	checkAcceptanceProtocol(t, c, r, s)
	checkAcceptanceForged(t, c, r, s)
	checkAcceptanceUngranted(t, c, r, s)
	checkAcceptanceIllegal(t, c, r, s)
}

// acceptanceSetup 在同一真实选账夹具上经回环登录取得独立会话，并准备预期表。
func acceptanceSetup(t *testing.T) acceptanceEnv {
	t.Helper()
	f := templateFixture(t)
	// 发单先密封请求摘要，装配合成用途才能实际核对无业务授权时的拒绝。
	f.http = server.NewPersonnelHTTP(f.platform, f.db.Client, keysFormal0037(t, "REASON"))
	// 会话由真实登录独立生成，不复用夹具自带的管理员令牌。
	session := perLoginHTTP(t, f, f.login)
	return acceptanceEnv{client: acceptanceLoopback(t, f.http, session.token), specs: acceptanceSpecs()}
}

// acceptanceCheck 对真实 OpenAPI 的全部人员路径逐一发出探针，客户端可指向任意独立实例的地址和会话。
func acceptanceCheck(t *testing.T, c acceptanceClient) {
	t.Helper()
	specs := acceptanceSpecs()
	// 逐条预检非空规范正文，避免把协议解析失败误作业务拒绝。
	for name, spec := range specs {
		if spec.body != "" && !json.Valid([]byte(spec.body)) {
			t.Fatalf("%s 规范正文不是合法 JSON", name)
		}
	}
	for _, r := range acceptanceRoutes(t, specs) {
		// 每条路径单独成子测试，日志按路径记录状态便于复查。
		t.Run(r.name, func(t *testing.T) { checkAcceptanceRoute(t, c, r, specs[r.name]) })
	}
	checkAcceptanceUndocumented(t, c)
}

// TestPERAcceptanceRoutes 以真实 OpenAPI 的 72 条人员路径逐一核对协议方法、未登录、无权和非法请求。
func TestPERAcceptanceRoutes(t *testing.T) {
	acceptanceCheck(t, acceptanceSetup(t).client)
}

// acceptanceMovementSpecs 四个独立服务共享人员前缀，正文按各自正式建单和查阅入口提供。
func acceptanceMovementSpecs() map[string]acceptanceSpec {
	const base = `{"requestId":"work-test","objectId":"a","employmentNo":"E999999","expectedVersion":"1",`
	const start = base + `"effectiveOn":"2026-01-01","reason":"合成变动",`
	const end = base + `"segmentNo":"S999999","lastDay":"2026-01-03","reason":"合成结束"}`
	return map[string]acceptanceSpec{
		"moves/create":            acceptanceHide(start + `"kind":"PROBATION"}`),
		"moves/pay":               acceptanceHide(`{"requestId":"pay-test","caseId":"999999"}`),
		"assignments/create":      acceptanceHide(start + `"kind":"PART_TIME","targetObjectId":"a","departmentId":"4001","positionKey":"post2","payGroup":"pay2","fte":"0.25","occupy":true}`),
		"assignments/end/preview": acceptanceDeny(end),
		"assignments/end":         acceptanceHide(end),
		"relations/create":        acceptanceHide(start + `"relation":"FULL_TIME","occupy":true}`),
		"exits/issue":             acceptanceHide(base + `"lastDay":"2026-01-03","reason":"CONTRACT_END","explanation":"合成离职"}`),
	}
}

// TestPER0066BoundMovement 登录且已具人员绑定但未获异动或离职授权时，写入不得靠查无原单挡住。
func TestPER0066BoundMovement(t *testing.T) {
	f := perFixture(t)
	id, login := bindEditor(t, f)
	directCommit(t, f, directRequest(t, f, id, "GRANT"))
	who := perLoginHTTP(t, f, login)
	client := acceptanceLoopback(t, f.http, who.token)
	// 每项使用与未绑定账号相同的完整规范正文，只改变会话身份。
	for name, spec := range acceptanceMovementSpecs() {
		t.Run(name, func(t *testing.T) {
			probe := acceptanceProbe{method: http.MethodPost, path: acceptanceRoot + name, body: spec.body, session: acceptanceValid}
			acceptanceWant(t, probe, client.send(t, probe), acceptanceDeny(spec.body))
		})
	}
}

// acceptancePageSpecs 使用完整的页面请求区分无权门店与隐藏的原单。
func acceptancePageSpecs() map[string]acceptanceSpec {
	const target = `"target":{"origin":"PAGE","objectId":"4001","sourceKey":"999999","sourceVersion":"1"` + acceptanceRevision + `}`
	const draft = `"requestId":"draft-test","content":{"terms":{"company":"co1","store":"4001"}}`
	const rev = `{"caseId":"999999"` + acceptanceRevision
	const arrange = `{"target":{"caseId":"999999","revisionId":"1","version":"1","fillEpoch":"1"},"requestId":"arrange-test",`
	// 修订的 move 字段直接复用异动建单正文。
	move := acceptanceMovementSpecs()["moves/create"].body
	return map[string]acceptanceSpec{
		"drafts/login":         acceptanceDeny(`{"store":"4001","login":"applicant"}`),
		"drafts/posts":         acceptanceDeny(`{"store":"4001","company":"co1","day":"2026-01-01","employment":"LABOR","page":1}`),
		"drafts/arrange":       acceptanceHide(arrange + acceptanceTerms + `}`),
		"drafts/entry/create":  acceptanceDeny(`{` + draft + `}`),
		"drafts/entry/save":    acceptanceDeny(`{` + draft + `,` + target + `}`),
		"drafts/entry/read":    acceptanceDeny(`{` + target + `}`),
		"drafts/revision/save": acceptanceHide(rev + `,"move":` + move + `}`),
		"drafts/revision/void": acceptanceHide(rev + `,"requestId":"void-test","confirm":true}`),
		"approvals/candidates": acceptanceHide(`{"caseId":"999999","revisionNo":"1","expectedVersion":"1","generation":1,"page":1,"pageSize":20}`),
		"approvals/compare":    acceptanceHide(`{"caseId":"999999","revisionNo":"1","expectedVersion":"1"}`),
	}
}

// TestPERPage0004OpeningRoutes 启用名单使用独立的连字符前缀，不混入原 71 条斜杠路由。
func TestPERPage0004OpeningRoutes(t *testing.T) {
	const prefix = "/admin/v1/enterprise-personnel-opening/"
	want := map[string]bool{"preview": true, "submit": true, "review": true, "template": true, "list": true, "detail": true}
	raw, err := os.ReadFile(acceptanceOpenAPI(t))
	ensure(t, err)
	// 复用验收扫描器，只保留原始前缀对应的六项。
	routes := acceptanceScan(bufio.NewScanner(strings.NewReader(strings.ReplaceAll(string(raw), prefix, acceptanceRoot+"opening/"))))
	for _, r := range routes {
		if !strings.HasPrefix(r.name, "opening/") {
			continue
		}
		key := strings.TrimPrefix(r.name, "opening/")
		if !want[key] || r.method != "POST" {
			t.Fatalf("重复或未登记的启用路径 %s", r.name)
		}
		delete(want, key)
	}
	if len(want) != 0 {
		t.Fatalf("缺失 %d 条启用路径", len(want))
	}
}
