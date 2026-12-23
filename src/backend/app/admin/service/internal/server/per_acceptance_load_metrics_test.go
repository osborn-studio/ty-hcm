//go:build perlive && linux

// 本文件只以内存样本和固定响应自测负载诊断逻辑，不连接数据库或任何真实服务。
package server_test

import (
	// 内存样本和固定响应所需的编码、容器与网络类型。
	"context"
	"encoding/json"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestPERAcceptanceLoadMetricsBudget 验证单请求硬超时沿用服务时限，P95目标不再充当超时。
func TestPERAcceptanceLoadMetricsBudget(t *testing.T) {
	// 硬超时必须等于 server/http.go 的现有服务时限十秒。
	if perLabLoadServiceTimeout != 10*time.Second {
		t.Fatalf("单请求硬超时必须为现有服务时限10秒，实际=%s", perLabLoadServiceTimeout)
	}
	// P95目标只用于验收判定，且明显小于服务时限。
	if perLabLoadTarget != 2*time.Second || perLabLoadTarget >= perLabLoadServiceTimeout {
		t.Fatalf("P95目标口径错误：%s", perLabLoadTarget)
	}
	// 失败后的等待固定为一百毫秒，终止上限按客户端数量放大。
	if perLabLoadFailureBackoff != 100*time.Millisecond || perLabLoadAbortFailures < perLabLoadUsers {
		t.Fatalf("退避或终止上限口径错误：%s %d", perLabLoadFailureBackoff, perLabLoadAbortFailures)
	}
}

// TestPERAcceptanceLoadMetricsTimeout 验证截止超时和服务端超时状态都计入独立的超时类别。
func TestPERAcceptanceLoadMetricsTimeout(t *testing.T) {
	deadline, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	<-deadline.Done()
	// 截止时间已到时归入超时类别，并带固定标签。
	result := perLabLoadFailure(deadline, context.DeadlineExceeded, perLabLoadClassConnect)
	if result.class != perLabLoadClassTimeout || !result.timedOut || result.label != "deadline" {
		t.Fatalf("截止超时归类错误：%s %t %s", result.class, result.timedOut, result.label)
	}
	// 504是服务端声明的超时，按状态归类的同时计入超时次数。
	gateway := perLabLoadNonOK(http.StatusGatewayTimeout, []byte(`{"reason":"GATEWAY_TIMEOUT"}`))
	if gateway.class != perLabLoadClassStatus || !gateway.timedOut || gateway.status != http.StatusGatewayTimeout {
		t.Fatal("504响应必须按状态归类并计入超时")
	}
}

// TestPERAcceptanceLoadMetricsConnect 验证连接被拒绝归入连接类别，类别键不含地址。
func TestPERAcceptanceLoadMetricsConnect(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 45489},
		Err: &os.SyscallError{Syscall: "connect", Err: syscall.ECONNREFUSED}}
	result := perLabLoadFailure(context.Background(), &url.Error{Op: "Post", URL: "http://127.0.0.1:45489/x", Err: refused}, perLabLoadClassConnect)
	bucket := perLabLoadBucket(result.class, result.label, result.status)
	// 类别键只含固定字面量，出现地址即视为泄露。
	if result.class != perLabLoadClassConnect || result.timedOut || bucket != "connect type=refused" {
		t.Fatalf("连接拒绝归类错误：%s", bucket)
	}
	if strings.Contains(bucket, "127.0.0.1") {
		t.Fatal("失败类别键不得包含地址")
	}
}

// perLabLoadReply 构造带固定正文的内存响应，只用于归类逻辑的自测。
func perLabLoadReply(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}

// TestPERAcceptanceLoadMetricsStatus 验证非200响应按状态码和已知原因枚举归类。
func TestPERAcceptanceLoadMetricsStatus(t *testing.T) {
	// 已知原因只保留枚举名，正文里的其他内容不进入类别键。
	result := perLabLoadRead(context.Background(), perLabLoadReply(429, `{"code":429,"reason":"PER_BUSY","message":"私密消息"}`))
	if bucket := perLabLoadBucket(result.class, result.label, result.status); bucket != "status=429 reason=PER_BUSY" {
		t.Fatalf("限流响应归类错误：%s", bucket)
	}
	// 未知原因、空原因和无法解析的正文一律记为unknown，绝不回显原文。
	for _, raw := range []string{`{"reason":"SECRET_REASON_0001"}`, `{"reason":""}`, `<html>私密内容</html>`} {
		got := perLabLoadRead(context.Background(), perLabLoadReply(503, raw))
		// 类别键必须是固定的unknown，出现原文字符即视为泄露。
		if key := perLabLoadBucket(got.class, got.label, got.status); key != "status=503 reason=unknown" {
			t.Fatalf("未知原因必须记为unknown：%s", key)
		}
	}
}

// TestPERAcceptanceLoadMetricsParse 验证状态200但无法解析为对象的正文归入解析类别。
func TestPERAcceptanceLoadMetricsParse(t *testing.T) {
	// 数组、裸文本和空正文都不是JSON对象。
	for _, raw := range []string{`[1,2]`, `not-json`, ``} {
		result := perLabLoadRead(context.Background(), perLabLoadReply(200, raw))
		// 状态为200而正文非法时只记录固定类型，不回显正文。
		if key := perLabLoadBucket(result.class, result.label, result.status); key != "parse type=json" {
			t.Fatalf("解析失败归类错误：%s", key)
		}
	}
}

// perLabLoadBrokenBody 模拟读取到一半就失败的响应正文。
type perLabLoadBrokenBody struct{}

// Read 返回固定的非超时错误。
func (perLabLoadBrokenBody) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

// Close 不持有任何资源。
func (perLabLoadBrokenBody) Close() error { return nil }

// perLabLoadLeakyBody 正常提供固定正文，但关闭时返回固定错误。
type perLabLoadLeakyBody struct {
	io.Reader // 固定的合法JSON正文来源
}

// Close 返回固定的非超时错误。
func (perLabLoadLeakyBody) Close() error { return io.ErrClosedPipe }

// TestPERAcceptanceLoadMetricsBody 验证读取正文失败归入读取类别并保留状态码。
func TestPERAcceptanceLoadMetricsBody(t *testing.T) {
	resp := &http.Response{StatusCode: http.StatusOK, Body: perLabLoadBrokenBody{}}
	// 正文被截断不是超时，归入读取类别并带固定标签。
	result := perLabLoadRead(context.Background(), resp)
	if result.class != perLabLoadClassRead || result.timedOut || result.status != http.StatusOK {
		t.Fatalf("读取失败归类错误：%s %t %d", result.class, result.timedOut, result.status)
	}
	// 类别键只含固定字面量。
	if bucket := perLabLoadBucket(result.class, result.label, result.status); bucket != "read type=eof" {
		t.Fatalf("读取失败类别键错误：%s", bucket)
	}
}

// TestPERAcceptanceLoadMetricsClose 验证正文读完但关闭失败时归入读取类别。
func TestPERAcceptanceLoadMetricsClose(t *testing.T) {
	resp := &http.Response{StatusCode: http.StatusOK, Body: perLabLoadLeakyBody{strings.NewReader(`{}`)}}
	// 关闭失败只在尚无类别时记为读取失败，类型名不含任何正文。
	result := perLabLoadRead(context.Background(), resp)
	if result.class != perLabLoadClassRead || result.status != http.StatusOK {
		t.Fatalf("关闭失败归类错误：%s %d", result.class, result.status)
	}
	// 类别键只由固定类别名和Go类型名组成。
	if !strings.HasPrefix(perLabLoadBucket(result.class, result.label, result.status), "read type=") {
		t.Fatalf("关闭失败类别键错误：%s", perLabLoadBucket(result.class, result.label, result.status))
	}
}

// perLabLoadPageBody 生成一页合法列表正文，传入的字段用于制造个别不符项。
func perLabLoadPageBody(t *testing.T, override object) string {
	t.Helper()
	items := make([]object, perLabLoadPage)
	page := object{"snapshot": "固定快照", "total": 100, "people": 100, "employments": 100, "segments": 100,
		"page": 1, "size": 20, "items": items}
	// 覆盖字段只为构造断言不符的样本，不包含任何真实人员内容。
	maps.Copy(page, override)
	raw, err := json.Marshal(page)
	ensure(t, err)
	return string(raw)
}

// perLabLoadAssertCase 核对一次200响应经业务断言后的固定类别键。
func perLabLoadAssertCase(t *testing.T, list bool, body, want string) {
	t.Helper()
	client := &perLabLoadClient{snapshot: "固定快照"}
	result := perLabLoadRead(context.Background(), perLabLoadReply(http.StatusOK, body))
	// 只比较类别键，不输出正文。
	if got := client.failure(list, result); got != want {
		t.Fatalf("断言归类错误：期望=%q 实际=%q", want, got)
	}
}

// TestPERAcceptanceLoadMetricsAssert 验证状态200但业务内容不符时按固定断言名归类。
func TestPERAcceptanceLoadMetricsAssert(t *testing.T) {
	// 快照、计数、分页和行数任一不符都按固定断言名归类，合法页面不产生类别键。
	perLabLoadAssertCase(t, true, perLabLoadPageBody(t, nil), "")
	perLabLoadAssertCase(t, true, perLabLoadPageBody(t, object{"snapshot": nil}), "assert type=snapshot")
	perLabLoadAssertCase(t, true, perLabLoadPageBody(t, object{"snapshot": "变化快照"}), "assert type=snapshot")
	perLabLoadAssertCase(t, true, perLabLoadPageBody(t, object{"total": 99}), "assert type=counts")
	perLabLoadAssertCase(t, true, perLabLoadPageBody(t, object{"page": 2}), "assert type=paging")
	perLabLoadAssertCase(t, true, perLabLoadPageBody(t, object{"items": []object{}}), "assert type=items")
	// 详情必须恰好只含一个当前段。
	perLabLoadAssertCase(t, false, `{"items":[{}]}`, "")
	perLabLoadAssertCase(t, false, `{"items":[]}`, "assert type=detailItems")
	perLabLoadAssertCase(t, false, `{}`, "assert type=detailItems")
}

// perLabLoadMixedMetric 构造三次成功、两次限流和一次超时的独占指标。
func perLabLoadMixedMetric() *perLabLoadMetric {
	metric := &perLabLoadMetric{}
	// 三次成功请求耗时依次为一、二、三毫秒。
	for index, elapsed := range []time.Duration{time.Millisecond, 2 * time.Millisecond, 3 * time.Millisecond} {
		metric.add(perLabLoadResult{elapsed: elapsed}, "", int64(index))
	}
	busy := perLabLoadResult{status: 429, class: perLabLoadClassStatus, label: "PER_BUSY", elapsed: time.Millisecond}
	// 两次限流发生在第五秒和第四十秒，十秒超时发生在第九秒。
	metric.add(busy, "status=429 reason=PER_BUSY", 5)
	metric.add(perLabLoadResult{class: perLabLoadClassTimeout, timedOut: true, elapsed: 10 * time.Second}, "timeout type=deadline", 9)
	metric.add(busy, "status=429 reason=PER_BUSY", 40)
	return metric
}

// TestPERAcceptanceLoadMetricsSamples 验证成功样本分位数不含失败，全部请求P95包含超时。
func TestPERAcceptanceLoadMetricsSamples(t *testing.T) {
	metric := perLabLoadMixedMetric()
	summary := perLabLoadSummarize(true, []*perLabLoadClient{{list: *metric}})
	// 成功样本只有一、二、三毫秒，分位数不受失败影响。
	if summary.p50 != 2*time.Millisecond || summary.p95 != 3*time.Millisecond || summary.maximum != 3*time.Millisecond {
		t.Fatalf("成功样本分位数被失败污染：p50=%s p95=%s max=%s", summary.p50, summary.p95, summary.maximum)
	}
	// 失败和超时独立计数，全部请求P95如实反映十秒超时。
	if summary.requests != 6 || summary.failed != 3 || summary.timeouts != 1 || summary.allP95 != 10*time.Second {
		t.Fatalf("计数或全部请求分位错误：请求=%d 失败=%d 超时=%d 全部P95=%s", summary.requests, summary.failed, summary.timeouts, summary.allP95)
	}
	// 全部成功才可能通过，含失败的汇总必须给出不达标结论。
	if perLabLoadVerdict(summary) == "" {
		t.Fatal("含失败的汇总不得判通过")
	}
}

// TestPERAcceptanceLoadMetricsFaults 验证失败表汇总次数并保留最早的首次失败秒数。
func TestPERAcceptanceLoadMetricsFaults(t *testing.T) {
	first, second := &perLabLoadMetric{}, &perLabLoadMetric{}
	busy := perLabLoadResult{status: 429, class: perLabLoadClassStatus, label: "PER_BUSY"}
	// 两个客户端的同类失败首次发生在不同秒数。
	first.add(busy, "status=429 reason=PER_BUSY", 7)
	_, fresh := second.add(busy, "status=429 reason=PER_BUSY", 3)
	// 同一客户端的同类失败只在首次出现时提示。
	if _, again := second.add(busy, "status=429 reason=PER_BUSY", 9); !fresh || again {
		t.Fatal("同类失败只应在首次出现时提示")
	}
	summary := perLabLoadSummarize(false, []*perLabLoadClient{{detail: *first}, {detail: *second}})
	// 汇总后次数相加，首次秒数取最早。
	if row := summary.failures["status=429 reason=PER_BUSY"]; row.count != 3 || row.first != 3 {
		t.Fatalf("失败汇总错误：次数=%d 首次=%d", row.count, row.first)
	}
}

// TestPERAcceptanceLoadMetricsVerdictPass 验证全部成功且两类P95均不超过两秒才判通过。
func TestPERAcceptanceLoadMetricsVerdictPass(t *testing.T) {
	// 成功样本和全部请求的P95恰好等于两秒仍算达标。
	summary := perLabLoadSummary{requests: 50, success: 50, allP95: perLabLoadTarget,
		perLabLoadLatency: perLabLoadLatency{p95: perLabLoadTarget}}
	if verdict := perLabLoadVerdict(summary); verdict != "" {
		t.Fatalf("达标样本不得判失败：%s", verdict)
	}
}

// TestPERAcceptanceLoadMetricsVerdictFail 验证剔除失败后分位数好看也不能判通过。
func TestPERAcceptanceLoadMetricsVerdictFail(t *testing.T) {
	// 首条含失败但成功样本P95很小，其后依次为超时、空跑和成功数不足。
	bad := []perLabLoadSummary{
		{requests: 50, success: 49, failed: 1, allP95: time.Millisecond, perLabLoadLatency: perLabLoadLatency{p95: time.Millisecond}},
		{requests: 50, success: 50, timeouts: 1},
		{requests: 0},
		{requests: 50, success: 49},
		// 最后两条分别是成功样本P95和全部请求P95超过两秒。
		{requests: 50, success: 50, perLabLoadLatency: perLabLoadLatency{p95: 2*time.Second + time.Millisecond}},
		{requests: 50, success: 50, allP95: 2*time.Second + time.Millisecond},
	}
	// 每一种都代表一种不得放行的情形。
	for _, summary := range bad {
		if verdict := perLabLoadVerdict(summary); verdict == "" {
			t.Fatalf("不达标样本被判通过：请求=%d 成功=%d 失败=%d 超时=%d", summary.requests, summary.success, summary.failed, summary.timeouts)
		}
	}
}

// perLabLoadTotal 返回一个客户端已完成的列表和详情请求数。
func perLabLoadTotal(client *perLabLoadClient) int {
	return client.list.requests + client.detail.requests
}

// perLabLoadFakeTransport 以固定行为代替真实回环，只用于调度逻辑的自测。
type perLabLoadFakeTransport func(*http.Request) (*http.Response, error)

// RoundTrip 执行预设行为。
func (f perLabLoadFakeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// perLabLoadFakeReply 按请求路径返回合法的列表或详情正文。
func perLabLoadFakeReply(req *http.Request, page string) *http.Response {
	// 详情只需一个当前段，列表沿用与真实预热相同的合法页面。
	if strings.HasSuffix(req.URL.Path, "detail") {
		return perLabLoadReply(http.StatusOK, `{"items":[{}]}`)
	}
	return perLabLoadReply(http.StatusOK, page)
}

// perLabLoadFakeClient 建立不依赖真实服务的客户端，失败时模拟连接被拒绝。
func perLabLoadFakeClient(t *testing.T, ok bool) *perLabLoadClient {
	t.Helper()
	page := perLabLoadPageBody(t, nil)
	transport := perLabLoadFakeTransport(func(req *http.Request) (*http.Response, error) {
		// 失败分支只返回未取得响应的连接错误，不包含任何地址信息。
		if !ok {
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}
		}
		return perLabLoadFakeReply(req, page), nil
	})
	// 保留域名不会被解析，传输层已被替换，任何情况下都不产生真实网络连接。
	return &perLabLoadClient{baseURL: "http://per-lab.invalid/admin/v1/", snapshot: "固定快照",
		listBody: []byte("{}"), detailBody: []byte("{}"), http: &http.Client{Transport: transport}}
}

// TestPERAcceptanceLoadMetricsBackoff 验证只有失败后才等待，正常请求完全不等待。
func TestPERAcceptanceLoadMetricsBackoff(t *testing.T) {
	// 失败客户端每次失败后等待一百毫秒，半秒内只可能有个位数请求。
	failing := perLabLoadFakeClient(t, false)
	run := perLabLoadDrive(t, []*perLabLoadClient{failing}, 500*time.Millisecond, 1<<62)
	if total := perLabLoadTotal(failing); total == 0 || total > 8 {
		t.Fatalf("失败后应等待一百毫秒：请求数=%d 耗时=%s", total, run.elapsed)
	}
	// 成功客户端不等待，同样时间内请求数远多于失败客户端。
	passing := perLabLoadFakeClient(t, true)
	perLabLoadDrive(t, []*perLabLoadClient{passing}, 500*time.Millisecond, 1<<62)
	if total := perLabLoadTotal(passing); total < 100 {
		t.Fatalf("正常请求不得等待：请求数=%d", total)
	}
}

// TestPERAcceptanceLoadMetricsAbort 验证失败过多时受控提前终止且绝不判通过。
func TestPERAcceptanceLoadMetricsAbort(t *testing.T) {
	clients := []*perLabLoadClient{perLabLoadFakeClient(t, false), perLabLoadFakeClient(t, false)}
	// 上限五次失败，远小于十秒时长内可能发生的失败数。
	run := perLabLoadDrive(t, clients, 10*time.Second, 5)
	// 两个客户端合计五次失败时，必有一个客户端至少经历两轮一百毫秒等待。
	if !run.aborted.Load() || run.failures.Load() < 5 || run.elapsed < 200*time.Millisecond || run.elapsed >= 10*time.Second {
		t.Fatalf("未受控终止：终止=%t 失败=%d 耗时=%s", run.aborted.Load(), run.failures.Load(), run.elapsed)
	}
	// 提前终止后的汇总仍按失败处理，两类接口均不得判通过。
	if perLabLoadVerdict(perLabLoadSummarize(true, clients)) == "" || perLabLoadVerdict(perLabLoadSummarize(false, clients)) == "" {
		t.Fatal("提前终止后不得判通过")
	}
}
