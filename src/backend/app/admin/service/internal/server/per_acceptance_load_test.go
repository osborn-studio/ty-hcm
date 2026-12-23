//go:build perlive && linux

// 本文件以五十个独立真实会话持续压测同一名册回环服务。
package server_test

import (
	// 编码、数学和容器组件只服务于固定请求、内容校验和结果汇总。
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	// 网络类型只用于把连接错误映射成不含地址的固定类别。
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	// 账号查询和视图组件沿用原夹具的批量只读核对。
	"go-wind-admin/app/admin/service/internal/data/ent/user"
	"go-wind-admin/pkg/entgo/viewer"
)

// 固定客户端规模、分页大小和各项时限，防止诊断参数改变验收口径。
const (
	perLabLoadUsers = 50 // 固定独立客户端数量
	perLabLoadPage  = 20 // 每页实际读取的名册行数
	// 单请求硬超时沿用 server/http.go 的现有服务时限，不得再用P95目标代替。
	perLabLoadServiceTimeout = 10 * time.Second // 持续执行时每个请求的服务时限
	perLabLoadWarmTimeout    = 30 * time.Second // 登录和预热等待服务自身时限后的响应
	perLabLoadTarget         = 2 * time.Second  // 列表和详情各自的P95目标
	// 只有失败后该客户端才等待，累计失败过多时提前受控终止。
	perLabLoadFailureBackoff = 100 * time.Millisecond // 单次失败后的等待
	perLabLoadAbortFailures  = perLabLoadUsers * 100  // 累计失败提前终止的上限
)

// TestPERAcceptanceLoad 验证五十账号在持续交替查询下无错误且两类 P95 均达标。
func TestPERAcceptanceLoad(t *testing.T) {
	t.Setenv("PER_LAB_QUIET", "1")
	a, spec := perLabVolume(t)
	clients := perLabLoadClients(t, a, spec)
	seconds := perLabLoadSeconds(t)
	// 所有客户端同时起步，正常请求没有任何思考或休眠间隔。
	run := perLabLoadDrive(t, clients, time.Duration(seconds)*time.Second, perLabLoadAbortFailures)
	perLabLoadReport(t, clients, seconds, run)
}

// perLabLoadSeconds 默认执行五分钟，短时长只供诊断使用。
func perLabLoadSeconds(t *testing.T) int {
	t.Helper()
	raw := os.Getenv("PER_LAB_SECONDS")
	if raw == "" {
		return 300
	}
	seconds, err := strconv.Atoi(raw)
	// 非整数和非正数都可能把验收退化成空跑。
	if err != nil || seconds <= 0 {
		t.Fatal("PER_LAB_SECONDS 必须为正整数秒数")
	}
	return seconds
}

// perLabLoadIdentity 保存一个账号的真实授权、登录和独立自然人关系。
type perLabLoadIdentity struct {
	userID    uint32 // 平台账号编号
	personKey string // 当前核准自然人键
	token     string // 登录接口签发的独立会话
}

// perLabLoadPrepare 新增四十九人并与原reader组成五十个独立身份。
func perLabLoadPrepare(t *testing.T, a *approvalEnv) []perLabLoadIdentity {
	t.Helper()
	perLabLoadPeople(t, a)
	identities := []perLabLoadIdentity{perLabLoadOriginal(t, a)}
	// 每个新增账号都经编辑器、直授和登录三个真实业务入口。
	for number := 2; number <= perLabLoadUsers; number++ {
		identities = append(identities, perLabLoadAccount(t, a, number))
	}
	perLabLoadVerifyUnique(t, identities)
	perLabLoadVerifyLinks(t, a, identities)
	return identities
}

// perLabLoadPeople 在核准目录副本中追加四十九个独立合成自然人。
func perLabLoadPeople(t *testing.T, a *approvalEnv) {
	t.Helper()
	raw, err := os.ReadFile(os.Getenv("PLAT_VERIFIED_PEOPLE_FILE"))
	ensure(t, err)
	var rows []object
	ensure(t, json.Unmarshal(raw, &rows))
	// 人员键、证据引用和账号序号一一对应，不复用原审批人。
	for number := 2; number <= perLabLoadUsers; number++ {
		key := fmt.Sprintf("load-person-%02d", number)
		rows = append(rows, object{"tenantId": a.book.TenantID, "bookId": fmt.Sprint(a.book.ID),
			"personKey": key, "name": "合成负载成员", "evidenceRef": key + "-evidence"})
	}
	raw, err = json.Marshal(rows)
	ensure(t, err)
	path := filepath.Join(t.TempDir(), "load-people.json")
	ensure(t, os.WriteFile(path, raw, 0o600))
	t.Setenv("PLAT_VERIFIED_PEOPLE_FILE", path)
}

// perLabLoadOriginal 找回原reader的账号编号，保留其真实会话。
func perLabLoadOriginal(t *testing.T, a *approvalEnv) perLabLoadIdentity {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	name := a.reader.login["username"].(string)
	id := a.db.Client.User.Query().Where(user.Username(name)).OnlyIDX(ctx)
	// 原reader已在真实入职夹具中绑定m1并取得一店名册资格。
	return perLabLoadIdentity{userID: id, personKey: "m1", token: a.reader.token}
}

// perLabLoadAccount 真实开立并授权一个独立账号，再直接登录回环服务。
func perLabLoadAccount(t *testing.T, a *approvalEnv, number int) perLabLoadIdentity {
	t.Helper()
	in := editorInput(t, a.fixture)
	data := in["directory"].(object)["data"].(object)
	data["username"] = fmt.Sprintf("load_member_%02d", number)
	key := fmt.Sprintf("load-person-%02d", number)
	in["personKey"] = key
	a.call(t, editorPath+"/preview", in, 200)
	id := perLabLoadUserID(t, a.call(t, editorPath+"/apply", in, 200)["id"])
	// 只通过既有权限入口授予与其他人相同的一店名册查看资格。
	perDirect(t, a.fixture, id, "roster")
	login := object{"username": data["username"], "password": data["password"], "grant_type": "password"}
	return perLabLoadIdentity{userID: id, personKey: key, token: perLabLoadLogin(t, a, login)}
}

// perLabLoadUserID 只接受真实开户回执中的正整数账号编号。
func perLabLoadUserID(t *testing.T, value any) uint32 {
	t.Helper()
	number, ok := value.(float64)
	// JSON编号必须可无损转为平台uint32主键。
	if !ok || number <= 0 || number > math.MaxUint32 || number != math.Trunc(number) {
		t.Fatal("真实开户回执缺少有效账号编号")
	}
	return uint32(number)
}

// perLabLoadLogin 不经过httptest，直接取得回环服务签发的新令牌。
func perLabLoadLogin(t *testing.T, a *approvalEnv, login object) string {
	t.Helper()
	client := perLabLoadHTTPClient()
	defer client.Transport.(*http.Transport).CloseIdleConnections()
	spec := perLabLoadRequestSpec{url: perLabLoadURL(t, a, "login"), body: perLabLoadMarshal(t, login), timeout: perLabLoadWarmTimeout}
	result := perLabLoadRequest(context.Background(), client, "", spec)
	token, _ := result.body["access_token"].(string)
	// 登录失败只报告固定失败类别和耗时，不输出账号、口令和响应原文。
	failure := perLabLoadBucket(result.class, result.label, result.status)
	if result.class == perLabLoadClassNone && token == "" {
		failure = perLabLoadBucket(perLabLoadClassAssert, "token", result.status)
	}
	if failure != "" {
		t.Fatalf("独立合成账号未能通过真实登录：%s 耗时=%s", failure, result.elapsed)
	}
	return token
}

// perLabLoadURL 从现有perlive适配器取得已核准的真实回环地址。
func perLabLoadURL(t *testing.T, a *approvalEnv, path string) string {
	t.Helper()
	lab, ok := a.reader.http.(*perLabService)
	if !ok || lab.addr == "" {
		t.Fatal("当前名册夹具未接入perlive真实回环服务")
	}
	return "http://" + lab.addr + "/admin/v1/" + path
}

// perLabLoadVerifyUnique 在压测前拒绝账号、人员或令牌重复。
func perLabLoadVerifyUnique(t *testing.T, identities []perLabLoadIdentity) {
	t.Helper()
	users, people, tokens := map[uint32]bool{}, map[string]bool{}, map[string]bool{}
	if len(identities) != perLabLoadUsers {
		t.Fatal("负载身份数量不是五十个")
	}
	// 三类键分别构成集合，禁止同账号多令牌充当多客户端。
	for _, identity := range identities {
		duplicate := users[identity.userID] || people[identity.personKey] || tokens[identity.token]
		if identity.userID == 0 || identity.personKey == "" || identity.token == "" || duplicate {
			t.Fatal("负载账号、独立人员或访问令牌存在重复或空值")
		}
		users[identity.userID], people[identity.personKey], tokens[identity.token] = true, true, true
	}
}

// perLabLoadVerifyLinks 批量回读成员和当前人员绑定，避免逐账号查库。
func perLabLoadVerifyLinks(t *testing.T, a *approvalEnv, identities []perLabLoadIdentity) {
	t.Helper()
	members := perLabLoadMemberships(t, a)
	bindings := perLabLoadBindings(t, a)
	// 每个账号必须各有成员行，且当前自然人绑定与核准目录一致。
	for _, identity := range identities {
		if members[identity.userID] == 0 || bindings[identity.userID] != identity.personKey {
			t.Fatal("负载账号缺少独立成员或独立人员绑定")
		}
	}
}

// perLabLoadMemberships 一次查询建立账号到成员编号的内存映射。
func perLabLoadMemberships(t *testing.T, a *approvalEnv) map[uint32]uint32 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	rows := a.db.Client.Membership.Query().AllX(ctx)
	result := make(map[uint32]uint32, len(rows))
	// 仅在内存整理批量结果，不在循环中访问数据库。
	for _, row := range rows {
		if row.UserID != nil {
			result[*row.UserID] = row.ID
		}
	}
	return result
}

// perLabLoadBindings 一次查询建立账号到当前自然人键的内存映射。
func perLabLoadBindings(t *testing.T, a *approvalEnv) map[uint32]string {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	rows := a.db.Client.HcmPersonBinding.Query().AllX(ctx)
	result := make(map[uint32]string, len(rows))
	// 已结束绑定留作历史，不参与当前五十人关系核对。
	for _, row := range rows {
		if row.EndedAt == nil {
			result[uint32(row.UserID)] = row.PersonKey
		}
	}
	return result
}

// perLabLoadClient 每个goroutine独占客户端、请求快照和指标，避免共享锁影响计时。
type perLabLoadClient struct {
	token      string           // 独立真实访问令牌
	http       *http.Client     // 独立连接池和传输状态
	baseURL    string           // 同一perlive回环服务地址
	query      object           // 当前账号预热取得的分页查询
	listBody   []byte           // 固定列表请求正文
	detailBody []byte           // 固定选中行详情正文
	snapshot   string           // 当前会话真实分页快照
	list       perLabLoadMetric // 列表请求指标
	detail     perLabLoadMetric // 详情请求指标
}

// perLabLoadClients 创建五十个客户端并逐账号预热列表及详情。
func perLabLoadClients(t *testing.T, a *approvalEnv, spec object) []*perLabLoadClient {
	t.Helper()
	identities := perLabLoadPrepare(t, a)
	query := object{"day": spec["arrivalDate"], "store": "4001", "page": 1, "size": perLabLoadPage, "orderBy": "store"}
	clients := make([]*perLabLoadClient, 0, perLabLoadUsers)
	// 预热不计入负载指标，所有身份均须先证明可读真实内容。
	for _, identity := range identities {
		client := perLabLoadNewClient(t, a, identity, query)
		perLabLoadWarm(t, client)
		clients = append(clients, client)
	}
	t.Cleanup(func() { perLabLoadCloseClients(clients) })
	return clients
}

// perLabLoadNewClient 建立一个独立传输客户端和首屏请求。
func perLabLoadNewClient(t *testing.T, a *approvalEnv, identity perLabLoadIdentity, query object) *perLabLoadClient {
	t.Helper()
	q := maps.Clone(query)
	return &perLabLoadClient{token: identity.token, http: perLabLoadHTTPClient(), query: q,
		baseURL: perLabLoadURL(t, a, ""), listBody: perLabLoadMarshal(t, q)}
}

// perLabLoadHTTPClient 每个账号仅保留一条空闲连接，请求仍独立计时。
func perLabLoadHTTPClient() *http.Client {
	// 不设置幂等键，POST请求不会被传输层自动重发，失败不会被重试掩盖。
	transport := &http.Transport{Proxy: nil, MaxIdleConns: 1, MaxIdleConnsPerHost: 1, MaxConnsPerHost: 1}
	return &http.Client{Transport: transport}
}

// perLabLoadCloseClients 在整体验收结束后释放五十个连接池。
func perLabLoadCloseClients(clients []*perLabLoadClient) {
	// 不在请求路径中关闭连接，避免影响正常复用和计时。
	for _, client := range clients {
		client.http.Transport.(*http.Transport).CloseIdleConnections()
	}
}

// perLabLoadWarm 预热首屏和选中行详情，且验证真实返回内容。
func perLabLoadWarm(t *testing.T, client *perLabLoadClient) {
	t.Helper()
	result := client.roundTrip(context.Background(), true, perLabLoadWarmTimeout)
	// 预热失败只报告固定失败类别和耗时，不输出账号、令牌和响应原文。
	if failure := client.failure(true, result); failure != "" {
		t.Fatalf("独立账号预热列表失败：%s 耗时=%s", failure, result.elapsed)
	}
	perLabLoadWarmTarget(t, client, result.body)
	result = client.roundTrip(context.Background(), false, perLabLoadWarmTimeout)
	// 详情也必须完成真实授权、读取和解析后才算预热成功。
	if failure := client.failure(false, result); failure != "" {
		t.Fatalf("独立账号预热详情失败：%s 耗时=%s", failure, result.elapsed)
	}
}

// perLabLoadWarmTarget 固定真实快照和首屏选中行键，形成后续详情请求。
func perLabLoadWarmTarget(t *testing.T, client *perLabLoadClient, page object) {
	t.Helper()
	snapshot, ok := page["snapshot"].(string)
	items, _ := page["items"].([]any)
	if !ok || snapshot == "" || len(items) != perLabLoadPage {
		t.Fatal("真实列表缺少分页快照或首屏内容")
	}
	row, ok := items[0].(object)
	key, keyOK := row["key"].(string)
	// 行键只能来自真实列表，测试不得自行构造人员行键。
	if !ok || !keyOK || key == "" {
		t.Fatal("真实列表缺少选中行键")
	}
	client.snapshot, client.query["snapshot"] = snapshot, snapshot
	client.listBody = perLabLoadMarshal(t, client.query)
	client.detailBody = perLabLoadMarshal(t, object{"query": client.query, "key": key})
}

// failure 返回本次请求的固定失败类别键，成功时为空串。
func (c *perLabLoadClient) failure(list bool, result perLabLoadResult) string {
	if result.class != perLabLoadClassNone {
		return perLabLoadBucket(result.class, result.label, result.status)
	}
	// 状态为200且正文解析成功后，继续核对业务内容。
	if label := c.assert(list, result); label != "" {
		return perLabLoadBucket(perLabLoadClassAssert, label, result.status)
	}
	return ""
}

// assert 在状态为200且解析成功后核对业务内容，返回固定不符项名称或空串。
func (c *perLabLoadClient) assert(list bool, result perLabLoadResult) string {
	if !list {
		// 详情必须恰好只含选中行的一个当前段。
		if sizeOf(result.body["items"]) != 1 {
			return "detailItems"
		}
		return ""
	}
	return perLabLoadListAssert(c.snapshot, result.body)
}

// perLabLoadListAssert 检查快照一致，再核对分页和三类事实计数。
func perLabLoadListAssert(snapshot string, page object) string {
	current, ok := page["snapshot"].(string)
	// 快照必须存在，且与预热后固定到请求里的快照保持一致。
	if !ok || current == "" || snapshot != "" && current != snapshot {
		return "snapshot"
	}
	return perLabLoadCountAssert(page)
}

// perLabLoadCountAssert 检查首店总量、分页号和首屏行数，返回首个不符项。
func perLabLoadCountAssert(page object) string {
	counts := fmt.Sprint(page["total"], page["people"], page["employments"], page["segments"])
	paging := fmt.Sprint(page["page"], page["size"])
	// 首店总量为一百，首屏二十行，分页号固定。
	switch {
	case counts != "100 100 100 100":
		return "counts"
	case paging != "1 20":
		return "paging"
	case sizeOf(page["items"]) != perLabLoadPage:
		return "items"
	}
	return ""
}

// perLabLoadRequestSpec 描述一次不记录正文的真实POST请求。
type perLabLoadRequestSpec struct {
	url     string        // 完整回环接口地址
	body    []byte        // 已编码的请求正文
	timeout time.Duration // 单次请求硬超时
}

// perLabLoadResult 只保留指标和内容校验所需结果，不输出错误原文。
type perLabLoadResult struct {
	status   int             // HTTP状态码，未收到响应时为零
	body     object          // 完整解析的JSON对象
	elapsed  time.Duration   // 从发起到读取解析完成的耗时
	class    perLabLoadClass // 失败类别，成功时为零值
	label    string          // 固定类型标签或已知原因枚举
	timedOut bool            // 是否为截止时间、网络超时或服务端超时状态
}

// roundTrip 在指定列表或详情路径上执行一次完整请求。
func (c *perLabLoadClient) roundTrip(ctx context.Context, list bool, timeout time.Duration) perLabLoadResult {
	path, body := rosterPath+"detail", c.detailBody
	// 列表和详情共用同一会话和请求快照，只更换路径与正文。
	if list {
		path, body = rosterPath+"list", c.listBody
	}
	spec := perLabLoadRequestSpec{url: c.baseURL + path, body: body, timeout: timeout}
	return perLabLoadRequest(ctx, c.http, c.token, spec)
}

// perLabLoadBuild 建立带单次硬超时的JSON请求，登录不带令牌。
func perLabLoadBuild(ctx context.Context, token string, spec perLabLoadRequestSpec) (*http.Request, context.CancelFunc, error) {
	requestCtx, cancel := context.WithTimeout(ctx, spec.timeout)
	req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, spec.url, bytes.NewReader(spec.body))
	// 建请求失败时立即释放上下文，避免泄漏定时器。
	if err != nil {
		cancel()
		return nil, cancel, err
	}
	req.Header.Set("Content-Type", "application/json")
	// 登录请求无令牌，其余请求只使用本人真实会话。
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req, cancel, nil
}

// perLabLoadRequest 计时覆盖建请求、传输、完整读取、关闭和JSON解析。
func perLabLoadRequest(ctx context.Context, client *http.Client, token string, spec perLabLoadRequestSpec) (result perLabLoadResult) {
	started := time.Now()
	defer func() { result.elapsed = time.Since(started) }()
	req, cancel, err := perLabLoadBuild(ctx, token, spec)
	// 建请求失败只可能来自地址或正文，归入连接类别。
	if err != nil {
		result.class, result.label = perLabLoadClassConnect, "request"
		return result
	}
	defer cancel()
	resp, err := client.Do(req)
	// 未取得响应时按超时或连接类别记录，不保存错误原文。
	if err != nil {
		return perLabLoadFailure(req.Context(), err, perLabLoadClassConnect)
	}
	return perLabLoadRead(req.Context(), resp)
}

// perLabLoadRead 完整消费并关闭响应，再解析JSON并给出失败类别。
func perLabLoadRead(ctx context.Context, resp *http.Response) (result perLabLoadResult) {
	result.status = resp.StatusCode
	raw, err := io.ReadAll(resp.Body)
	closeErr := resp.Body.Close()
	// 读取正文失败按超时或读取类别记录，并保留已取得的状态码。
	if err != nil {
		result = perLabLoadFailure(ctx, err, perLabLoadClassRead)
		result.status = resp.StatusCode
		return result
	}
	result = perLabLoadDecode(resp.StatusCode, raw)
	// 关闭失败只在尚未归类时记为读取失败，不覆盖已有类别。
	if closeErr != nil && result.class == perLabLoadClassNone {
		result.class, result.label = perLabLoadClassRead, "close"
	}
	return result
}

// perLabLoadDecode 对已完整读取的正文按状态码和JSON对象解析结果归类。
func perLabLoadDecode(status int, raw []byte) (result perLabLoadResult) {
	result.status = status
	// 非200响应先按状态归类，正文可解析时再补充已知原因枚举。
	if status != http.StatusOK {
		return perLabLoadNonOK(status, raw)
	}
	// 只有完整正文成功解析为对象才进入业务内容校验。
	if err := json.Unmarshal(raw, &result.body); err != nil {
		result.class, result.label = perLabLoadClassParse, "json"
	}
	return result
}

// perLabLoadNonOK 为非200响应生成状态类别，原因只保留已知枚举。
func perLabLoadNonOK(status int, raw []byte) perLabLoadResult {
	result := perLabLoadResult{status: status, class: perLabLoadClassStatus, label: perLabLoadReason(raw)}
	// 408和504是服务端声明的超时状态，同样计入超时次数。
	result.timedOut = status == http.StatusRequestTimeout || status == http.StatusGatewayTimeout
	return result
}

// perLabLoadReason 解析错误正文中的reason，只返回固定已知枚举，其余一律unknown。
func perLabLoadReason(raw []byte) string {
	var body object
	if err := json.Unmarshal(raw, &body); err != nil {
		return "unknown"
	}
	// 原文可能含任意内容，只做集合成员判断，绝不回显。
	reason, _ := body["reason"].(string)
	if slices.Contains(perLabLoadReasons, reason) {
		return reason
	}
	return "unknown"
}

// perLabLoadReasons 是名册读取链路上固定已知的业务原因，其他原因一律记为unknown。
var perLabLoadReasons = []string{
	// 人员入口对登录、越权、状态、限流和依赖问题给出的业务原因。
	"PER_INVALID", "SESSION_INVALID", "PER_FORBIDDEN", "PER_NOT_FOUND", "PER_CONFLICT", "PER_BUSY", "PER_UNAVAILABLE",
	// Kratos 框架在解码、校验和恢复时给出的固定原因。
	"CODEC", "VALIDATOR", "RECOVERY",
}

// perLabLoadFailure 把未取得完整结果的错误归入超时或调用方给定的类别。
func perLabLoadFailure(ctx context.Context, err error, fallback perLabLoadClass) perLabLoadResult {
	var request *url.Error
	// 传输层错误包在url.Error里，先取内层错误再判断类型和超时。
	if errors.As(err, &request) {
		err = request.Err
	}
	timedOut := perLabLoadTimedOut(ctx, err)
	// 超时单独成类，其余错误按发生阶段归入连接或读取类别。
	class := fallback
	if timedOut {
		class = perLabLoadClassTimeout
	}
	return perLabLoadResult{class: class, label: perLabLoadNetLabel(err), timedOut: timedOut}
}

// perLabLoadTimedOut 识别请求截止和网络超时，不记录错误内容。
func perLabLoadTimedOut(ctx context.Context, err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) || os.IsTimeout(err)
}

// perLabLoadNetLabel 把网络错误映射成不含地址和原文的固定标签。
func perLabLoadNetLabel(err error) string {
	var op *net.OpError
	switch {
	case errors.Is(err, context.DeadlineExceeded), os.IsTimeout(err):
		return "deadline"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "refused"
	// 对端重置或己方管道断裂都说明连接被中断。
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return "reset"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "eof"
	case errors.As(err, &op):
		return op.Op
	}
	// 其余错误只保留Go类型名，类型名不含地址、账号或响应内容。
	return fmt.Sprintf("%T", err)
}

// perLabLoadClass 是失败的固定类别，名称只用于安全输出。
type perLabLoadClass uint8

// 固定失败类别：连接、超时、读取、解析、状态和断言。
const (
	perLabLoadClassNone    perLabLoadClass = iota // 成功
	perLabLoadClassConnect                        // 建连、写入、重置或断开
	perLabLoadClassTimeout                        // 超过服务时限或网络超时
	perLabLoadClassRead                           // 读取或关闭响应失败
	perLabLoadClassParse                          // 正文不是合法JSON对象
	perLabLoadClassStatus                         // 收到完整的非200响应
	perLabLoadClassAssert                         // HTTP为200但业务内容不符
)

// String 返回固定英文类别名。
func (c perLabLoadClass) String() string {
	// 顺序与枚举定义一致，越界按未知处理。
	names := [...]string{"none", "connect", "timeout", "read", "parse", "status", "assert"}
	if int(c) >= len(names) {
		return "unknown"
	}
	return names[c]
}

// perLabLoadBucket 生成只含固定字面量的失败类别键，不含任何响应或地址原文。
func perLabLoadBucket(class perLabLoadClass, label string, status int) string {
	// 成功不产生类别键。
	if class == perLabLoadClassNone {
		return ""
	}
	// 非成功状态按状态码和已知原因枚举区分。
	if class == perLabLoadClassStatus {
		return fmt.Sprintf("status=%d reason=%s", status, label)
	}
	if label == "" {
		return class.String()
	}
	return class.String() + " type=" + label
}

// perLabLoadRun 管理同时起跑、活动并发数、失败退避和受控终止。
type perLabLoadRun struct {
	ctx      context.Context    // 整轮负载截止时间或提前终止信号
	cancel   context.CancelFunc // 结束后统一释放上下文
	started  time.Time          // 共同起跑闸门放行的时刻
	start    chan struct{}      // 五十客户端共同起跑闸门
	ready    sync.WaitGroup     // 起跑前就绪计数
	done     sync.WaitGroup     // 全部客户端退出计数
	active   atomic.Int32       // 当前活动客户端数量
	peak     atomic.Int32       // 实际达到的最大并发数
	failures atomic.Int64       // 全部客户端累计失败数
	aborted  atomic.Bool        // 失败过多时提前受控终止
	// 以下三项只在起跑前写入或结束后读取，运行期间不会被并发修改。
	live    func(kind, bucket string, at int64) // 某类失败首次出现时的即时提示
	limit   int64                               // 累计失败达到此数提前受控终止
	elapsed time.Duration                       // 起跑到全部客户端退出的实际时长
}

// perLabLoadDrive 同时启动五十个连续客户端，等待完整时长或受控终止。
func perLabLoadDrive(t *testing.T, clients []*perLabLoadClient, duration time.Duration, limit int64) *perLabLoadRun {
	run := &perLabLoadRun{start: make(chan struct{}), limit: limit, live: perLabLoadLive(t)}
	run.ready.Add(len(clients))
	run.done.Add(len(clients))
	// 每个客户端独占一个goroutine，启动前不计入负载窗口。
	for _, client := range clients {
		go run.worker(client)
	}
	run.ready.Wait()
	run.ctx, run.cancel = context.WithTimeout(context.Background(), duration)
	run.started = time.Now()
	close(run.start)
	run.done.Wait()
	run.elapsed = time.Since(run.started)
	run.cancel()
	return run
}

// perLabLoadLive 生成失败首次出现时的即时提示，内容只有类别、固定摘要和秒数。
func perLabLoadLive(t *testing.T) func(kind, bucket string, at int64) {
	return func(kind, bucket string, at int64) {
		t.Logf("PER_LAB_LOAD_FIRST kind=%s %s at=%ds", kind, bucket, at)
	}
}

// worker 在固定客户端上严格交替列表和详情，没有任何思考等待。
func (r *perLabLoadRun) worker(client *perLabLoadClient) {
	defer r.done.Done()
	r.ready.Done()
	<-r.start
	current := r.active.Add(1)
	defer r.active.Add(-1)
	r.raisePeak(current)
	// 整轮截止或受控终止只阻止新请求，在途请求按服务时限完整结束。
	for r.ctx.Err() == nil {
		if !r.step(client, true) || !r.step(client, false) {
			return
		}
	}
}

// step 执行一次请求：成功时不等待，失败时即时提示并短暂退避。
func (r *perLabLoadRun) step(client *perLabLoadClient, list bool) bool {
	bucket, first := client.measure(list, r.offset())
	// 正常请求完全不等待，立即进入下一次请求。
	if bucket == "" {
		return r.ctx.Err() == nil
	}
	if first {
		r.live(perLabLoadName(list), bucket, r.offset())
	}
	// 累计失败达到上限时提前受控终止，在途请求仍按服务时限自然结束。
	if r.failures.Add(1) >= r.limit && r.aborted.CompareAndSwap(false, true) {
		r.cancel()
	}
	r.pause()
	return r.ctx.Err() == nil
}

// pause 仅在失败后让该客户端等待一小段时间，避免持续错误风暴。
func (r *perLabLoadRun) pause() {
	timer := time.NewTimer(perLabLoadFailureBackoff)
	defer timer.Stop()
	// 等待可被整轮截止或受控终止打断。
	select {
	case <-timer.C:
	case <-r.ctx.Done():
	}
}

// offset 返回共同起跑至今的整秒数，用于记录失败首次发生的时刻。
func (r *perLabLoadRun) offset() int64 {
	return int64(time.Since(r.started) / time.Second)
}

// raisePeak 以原子比较更新实际活动客户端峰值。
func (r *perLabLoadRun) raisePeak(current int32) {
	// 仅在出现更高水位时尝试交换，避免额外定时采样。
	for {
		peak := r.peak.Load()
		if current <= peak || r.peak.CompareAndSwap(peak, current) {
			return
		}
	}
}

// measure 按服务自身时限执行一次请求并计入独占指标，返回失败类别键及其是否首次出现。
func (c *perLabLoadClient) measure(list bool, offset int64) (string, bool) {
	result := c.roundTrip(context.Background(), list, perLabLoadServiceTimeout)
	return c.metric(list).add(result, c.failure(list, result), offset)
}

// metric 按当前交替步骤选择独占指标。
func (c *perLabLoadClient) metric(list bool) *perLabLoadMetric {
	if list {
		return &c.list
	}
	return &c.detail
}

// perLabLoadMarshal 编码固定请求，错误时只报告阶段而不泄露正文。
func perLabLoadMarshal(t *testing.T, value any) []byte {
	t.Helper()
	body, err := json.Marshal(value)
	ensure(t, err)
	return body
}

// perLabLoadMetric 保存单客户端单接口的计数、分类样本和失败类别表。
type perLabLoadMetric struct {
	requests int              // 已完整结束计时的请求数
	success  int              // 状态和内容均成功的请求数
	failed   int              // 任一失败请求数
	timeouts int              // 超时请求数
	ok       []time.Duration  // 仅成功请求的耗时样本
	bad      []time.Duration  // 失败请求的耗时样本
	failures perLabLoadFaults // 失败类别到次数和首次秒数
}

// add 在非共享客户端内记录一次结果，返回失败类别键及该类失败是否首次出现。
func (m *perLabLoadMetric) add(result perLabLoadResult, failure string, offset int64) (string, bool) {
	m.requests++
	// 状态和全部业务断言都成立的请求才进入成功样本。
	if failure == "" {
		m.success++
		m.ok = append(m.ok, result.elapsed)
		return "", false
	}
	return failure, m.fault(result, failure, offset)
}

// fault 记录一次失败的耗时、超时计数和失败类别。
func (m *perLabLoadMetric) fault(result perLabLoadResult, failure string, offset int64) bool {
	m.failed++
	if result.timedOut {
		m.timeouts++
	}
	// 失败样本单独保存，全部请求分位数由成功和失败样本合并得到。
	m.bad = append(m.bad, result.elapsed)
	if m.failures == nil {
		m.failures = perLabLoadFaults{}
	}
	return m.failures.note(failure, offset)
}

// perLabLoadFault 记录一类失败的累计次数和首次发生的秒数。
type perLabLoadFault struct {
	count int   // 该类失败累计次数
	first int64 // 起跑后首次发生的秒数
}

// perLabLoadFaults 以固定失败类别为键，每个键只对应一个安全类型摘要。
type perLabLoadFaults map[string]perLabLoadFault

// note 登记一次失败并返回该类失败是否首次出现，同类只保留首次发生的秒数。
func (f perLabLoadFaults) note(bucket string, offset int64) bool {
	row := f[bucket]
	row.count++
	// 首次出现时记录秒数，之后只累计次数。
	if row.count == 1 {
		row.first = offset
	}
	f[bucket] = row
	return row.count == 1
}

// perLabLoadMerge 把单客户端的失败表并入总表，总表保留最早的首次秒数。
func perLabLoadMerge(part, total perLabLoadFaults) {
	for bucket, row := range part {
		sum := total[bucket]
		// 总表已有更早记录时保留原秒数，否则沿用本客户端的首次秒数。
		if sum.count == 0 || row.first < sum.first {
			sum.first = row.first
		}
		sum.count += row.count
		total[bucket] = sum
	}
}

// perLabLoadLatency 保存成功请求的四个延迟指标。
type perLabLoadLatency struct {
	p50     time.Duration // 中位耗时
	p95     time.Duration // 九十五分位耗时
	p99     time.Duration // 九十九分位耗时
	maximum time.Duration // 最大耗时
}

// perLabLoadSummary 汇总一类接口的完整验收指标。
type perLabLoadSummary struct {
	perLabLoadLatency                  // 成功请求的延迟分位
	kind              string           // 列表或详情
	requests          int              // 总请求数
	success           int              // 成功请求数
	failed            int              // 失败请求数
	timeouts          int              // 超时请求数
	allP95            time.Duration    // 含失败在内全部请求的P95
	failures          perLabLoadFaults // 失败类别到次数和首次秒数
}

// counts 累加单个客户端的请求数、成功数、失败数和超时数。
func (s *perLabLoadSummary) counts(metric *perLabLoadMetric) {
	s.requests += metric.requests
	s.success += metric.success
	s.failed += metric.failed
	s.timeouts += metric.timeouts
}

// perLabLoadSummarize 合并五十份独占指标，成功样本和全部请求分别取分位数。
func perLabLoadSummarize(list bool, clients []*perLabLoadClient) perLabLoadSummary {
	summary := perLabLoadSummary{kind: perLabLoadName(list), failures: perLabLoadFaults{}}
	ok, bad := []time.Duration{}, []time.Duration{}
	// 压测结束后才合并，避免共享聚合影响请求延迟。
	for _, client := range clients {
		metric := client.metric(list)
		summary.counts(metric)
		ok, bad = append(ok, metric.ok...), append(bad, metric.bad...)
		perLabLoadMerge(metric.failures, summary.failures)
	}
	summary.perLabLoadLatency = perLabLoadQuantiles(ok)
	// 全部请求的P95单独汇总，失败和超时样本不得被剔除。
	all := append(slices.Clone(ok), bad...)
	slices.Sort(all)
	summary.allP95 = perLabLoadPercentile(all, 0.95)
	return summary
}

// perLabLoadQuantiles 对样本排序后按最近秩方法取分位数和最大值。
func perLabLoadQuantiles(samples []time.Duration) perLabLoadLatency {
	slices.Sort(samples)
	// 最大值即比例为百分之百的分位数，空样本保持零值。
	return perLabLoadLatency{p50: perLabLoadPercentile(samples, 0.50), p95: perLabLoadPercentile(samples, 0.95),
		p99: perLabLoadPercentile(samples, 0.99), maximum: perLabLoadPercentile(samples, 1)}
}

// perLabLoadPercentile 对已排序样本使用最近秩方法取分位数。
func perLabLoadPercentile(samples []time.Duration, ratio float64) time.Duration {
	if len(samples) == 0 {
		return 0
	}
	index := int(math.Ceil(float64(len(samples))*ratio)) - 1
	return samples[max(index, 0)]
}

// perLabLoadName 返回列表或详情的固定名称，只用于日志。
func perLabLoadName(list bool) string {
	if list {
		return "list"
	}
	return "detail"
}

// perLabLoadRate 计算成功率，空跑按百分之零处理。
func perLabLoadRate(summary perLabLoadSummary) float64 {
	if summary.requests == 0 {
		return 0
	}
	return 100 * float64(summary.success) / float64(summary.requests)
}

// perLabLoadVerdict 返回不达标的固定原因，全部达标时为空串。
func perLabLoadVerdict(summary perLabLoadSummary) string {
	// 空跑、任一失败或超时、成功率不足百分之百都使整体验收失败。
	if summary.requests == 0 || summary.failed != 0 || summary.timeouts != 0 || summary.success != summary.requests {
		return "失败或超时不为零"
	}
	// 成功样本的P95按目标判定，含失败的全部请求P95同样不得越过两秒。
	if summary.p95 > perLabLoadTarget || summary.allP95 > perLabLoadTarget {
		return "P95超过两秒"
	}
	return ""
}

// perLabLoadLogFaults 按固定顺序输出全部失败类别及其首次发生秒数。
func perLabLoadLogFaults(t *testing.T, kind string, faults perLabLoadFaults) {
	t.Helper()
	// 键只由固定类别、状态码和已知原因枚举组成，不含任何原文。
	for _, bucket := range slices.Sorted(maps.Keys(faults)) {
		row := faults[bucket]
		t.Logf("PER_LAB_LOAD_FAULT kind=%s %s count=%d first=%ds", kind, bucket, row.count, row.first)
	}
}

// perLabLoadCheck 输出成功率、延迟和失败类别，并执行硬性验收断言。
func perLabLoadCheck(t *testing.T, summary perLabLoadSummary) {
	t.Helper()
	t.Logf("PER_LAB_LOAD kind=%s requests=%d success=%d successRate=%.4f%% failed=%d timeouts=%d p50=%s p95=%s p99=%s max=%s allP95=%s",
		summary.kind, summary.requests, summary.success, perLabLoadRate(summary), summary.failed, summary.timeouts,
		summary.p50, summary.p95, summary.p99, summary.maximum, summary.allP95)
	perLabLoadLogFaults(t, summary.kind, summary.failures)
	// 判定不以成功样本为准，失败、超时和全部请求P95任一不达标即失败。
	if verdict := perLabLoadVerdict(summary); verdict != "" {
		t.Errorf("%s 负载验收失败（%s）：请求=%d 成功=%d 失败=%d 超时=%d 成功样本P95=%s 全部请求P95=%s",
			summary.kind, verdict, summary.requests, summary.success, summary.failed, summary.timeouts, summary.p95, summary.allP95)
	}
}

// perLabLoadCoverage 核对实际并发峰值和客户端覆盖。
func perLabLoadCoverage(t *testing.T, clients []*perLabLoadClient, peak int32) {
	t.Helper()
	idle := 0
	// 任一客户端缺少任一类请求都说明有效并发覆盖不足。
	for _, client := range clients {
		if client.list.requests == 0 || client.detail.requests == 0 {
			idle++
		}
	}
	if peak != perLabLoadUsers || idle != 0 {
		t.Errorf("并发不足：峰值=%d 未覆盖客户端=%d", peak, idle)
	}
}

// perLabLoadReport 完整记录两类指标，并检查失败、超时、提前终止、稳定时长和实际并发。
func perLabLoadReport(t *testing.T, clients []*perLabLoadClient, seconds int, run *perLabLoadRun) {
	t.Helper()
	t.Logf("PER_LAB_LOAD seconds=%d clients=%d peak=%d failures=%d aborted=%t elapsed=%s",
		seconds, len(clients), run.peak.Load(), run.failures.Load(), run.aborted.Load(), run.elapsed)
	perLabLoadCheck(t, perLabLoadSummarize(true, clients))
	perLabLoadCheck(t, perLabLoadSummarize(false, clients))
	perLabLoadCoverage(t, clients, run.peak.Load())
	// 未提前终止时实际持续时长不得短于要求，否则不算稳定压测。
	if !run.aborted.Load() && run.elapsed < time.Duration(seconds)*time.Second {
		t.Errorf("负载持续时长不足：要求=%d秒 实际=%s", seconds, run.elapsed)
	}
	// 失败过多而提前终止时整轮时长不足，必须直接判失败。
	if run.aborted.Load() {
		t.Fatalf("负载因累计失败达上限提前终止：失败=%d 未完成 %d 秒稳定压测", run.failures.Load(), seconds)
	}
}
