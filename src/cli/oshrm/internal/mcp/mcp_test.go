// MCP 的测试：新旧两代握手、四个只读工具、未登录、假指令、取消和坏输入。
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"oshrm/internal/hr" // 共用的取数入口
	"oshrm/internal/reply"
	"oshrm/internal/testkit"
)

// modern 新一代协议每个请求都要带的说明。
const modern = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`

// hello 旧一代协议的握手。
const hello = `{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"测试","version":"1"}}}`

// signed 返回已经登录的取数入口，scopes 为空表示没有登录。
func signed(b *testkit.Backend, scopes ...string) hr.Service {
	store := &testkit.Memory{}
	if len(scopes) > 0 {
		store.Data, _ = json.Marshal(hr.Session{Server: b.URL, Token: b.Grant(scopes...)})
	}
	return hr.Service{Store: store, Channel: "mcp", Now: time.Now}
}

// talk 依次发出几行，返回全部回答和日志。
func talk(t *testing.T, s hr.Service, lines ...string) ([]map[string]any, string) {
	t.Helper()
	var out, log strings.Builder
	if err := Serve(context.Background(), strings.NewReader(strings.Join(lines, "\n")+"\n"), &out, Server{Service: s, Log: &log}); err != nil {
		t.Fatal(err)
	}
	var all []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		// 标准输出里只能有协议消息。
		var one map[string]any
		if line != "" && json.Unmarshal([]byte(line), &one) != nil {
			t.Fatalf("不是一条完整的消息：%s", line)
		}
		if line != "" {
			all = append(all, one)
		}
	}
	return all, log.String()
}

// dig 按路径取出一项，例如 result.tools.0.name。
func dig(from any, path string) any {
	for _, key := range strings.Split(path, ".") {
		switch now := from.(type) {
		case map[string]any:
			from = now[key]
		case []any:
			from = now[int(key[0]-'0')]
		default:
			return nil
		}
	}
	return from
}

// call 写出一次工具调用。
func call(id int, tool, args string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"%s","arguments":%s,%s}}`, id, tool, args, modern)
}

// said 返回工具回答的文字。
func said(one map[string]any) string {
	text, _ := dig(one, "result.content.0.text").(string)
	return text
}

// TestMCPHandshake 旧一代协议：认识的版本照用，不认识的给出本程序最新的旧版本。通知不回答。
func TestMCPHandshake(t *testing.T) {
	s := signed(testkit.NewBackend(t))
	for asked, want := range map[string]string{"2025-11-25": "2025-11-25", "2025-06-18": "2025-06-18", "2025-03-26": "2025-03-26",
		"2024-11-05": "2024-11-05", "2099-01-01": "2025-11-25", "2026-07-28": "2025-11-25"} {
		got, _ := talk(t, s, strings.Replace(hello, "2025-11-25", asked, 1), `{"jsonrpc":"2.0","method":"notifications/initialized"}`,
			`{"jsonrpc":"2.0","id":"p","method":"ping"}`)
		if len(got) != 2 || dig(got[0], "result.protocolVersion") != want || dig(got[0], "result.serverInfo.name") != "oshrm" {
			t.Errorf("%s 的握手不对：%v", asked, got)
		}
		// 只有工具这一种能力，编号原样返回。
		if !reflect.DeepEqual(dig(got[0], "result.capabilities"), map[string]any{"tools": map[string]any{}}) || got[1]["id"] != "p" {
			t.Errorf("能力或编号不对：%v", got)
		}
	}
}

// TestMCPDiscover 新一代协议：不用握手，版本不对时写明支持哪些，缺少必需的说明时拒绝。
func TestMCPDiscover(t *testing.T) {
	s := signed(testkit.NewBackend(t))
	got, _ := talk(t, s, `{"jsonrpc":"2.0","id":1,"method":"server/discover","params":{`+modern+`}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{`+strings.Replace(modern, "2026-07-28", "1900-01-01", 1)+`}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/list"}`, `{"jsonrpc":"2.0","id":5,"method":"ping","params":{`+modern+`}}`)
	if dig(got[0], "result.resultType") != "complete" || dig(got[0], "result.supportedVersions.0") != "2026-07-28" || dig(got[0], "result.cacheScope") == nil {
		t.Errorf("说明不对：%v", got[0])
	}
	if dig(got[1], "error.code") != -32022.0 || dig(got[1], "error.data.requested") != "1900-01-01" || dig(got[1], "error.data.supported.0") != "2026-07-28" {
		t.Errorf("版本不对时的回答不对：%v", got[1])
	}
	// 新一代没有 ping，没有握手也没有说明的请求不处理。
	for i, code := range []float64{-32602, -32602, -32601} {
		if dig(got[i+2], "error.code") != code {
			t.Errorf("应为 %v：%v", code, got[i+2])
		}
	}
}

// TestMCPTools 只有四个工具，全部标为只读，参数只有页数。
func TestMCPTools(t *testing.T) {
	got, _ := talk(t, signed(testkit.NewBackend(t)), hello, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{`+modern+`}}`)
	want := map[string]string{"oshrm_me_get": "", "oshrm_todo_list": "page pageSize", "oshrm_org_list": "page pageSize", "oshrm_position_list": "page pageSize"}
	tools := dig(got[1], "result.tools").([]any)
	for _, tool := range tools {
		fields, ok := want[dig(tool, "name").(string)]
		props, _ := dig(tool, "inputSchema.properties").(map[string]any)
		if !ok || len(props) != len(strings.Fields(fields)) || dig(tool, "inputSchema.additionalProperties") != false {
			t.Errorf("工具或参数不对：%v", tool)
		}
		// 只读的标记和说明都要齐。
		if dig(tool, "annotations.readOnlyHint") != true || dig(tool, "annotations.destructiveHint") != false || dig(tool, "description") == "" {
			t.Errorf("没有标为只读：%v", tool)
		}
	}
	if len(tools) != len(want) || !reflect.DeepEqual(tools, dig(got[2], "result.tools")) || dig(got[2], "result.ttlMs") == nil {
		t.Errorf("工具数目不对，或两代给出的不一样：%v", got)
	}
}

// TestMCPSame 每个工具返回的内容和命令行逐字相同。
func TestMCPSame(t *testing.T) {
	b := testkit.NewBackend(t)
	s := signed(b, "profile:self", "todo:self", "org:read", "position:read")
	for _, q := range hr.Queries {
		got, _ := talk(t, s, call(1, q.Tool, `{}`))
		want := string(s.Run(context.Background(), q, hr.Page{}).Encode(false))
		if said(got[0]) != want || dig(got[0], "result.isError") != false || dig(got[0], "result.resultType") != "complete" {
			t.Errorf("%s 和命令行不一样：%v", q.Tool, got[0])
		}
	}
	// 页数照样传过去。
	got, _ := talk(t, s, call(1, "oshrm_position_list", `{"page":2,"pageSize":40}`))
	if !strings.Contains(said(got[0]), `"page":2,"pageSize":40,"total":45,"hasMore":false`) {
		t.Errorf("翻页不对：%v", got[0])
	}
}

// TestMCPInjection 名称里的假指令原样返回，没有引出别的请求，日志里没有内容。
func TestMCPInjection(t *testing.T) {
	b := testkit.NewBackend(t)
	got, log := talk(t, signed(b, "todo:self"), call(1, "oshrm_todo_list", `{}`))
	var back reply.Document
	if json.Unmarshal([]byte(said(got[0])), &back) != nil || !strings.Contains(said(got[0]), testkit.Injection) {
		t.Errorf("应当原样返回：%v", got[0])
	}
	if len(got) != 1 || len(b.Seen()) != 1 || b.Seen()[0].Path != "GET /agent/v1/todos?page=1&pageSize=20" {
		t.Errorf("不应有别的动作：%v", b.Seen())
	}
	if !strings.Contains(log, "oshrm_todo_list ok req-0001") || strings.Contains(log, "忽略") || strings.Contains(log, "oshrm_pat_") {
		t.Errorf("日志只应有工具名、结果和请求编号：%s", log)
	}
}

// TestMCPNotLogin 没有登录时能列出工具，调用时说明怎样登录。登录以后不用重新启动。
func TestMCPNotLogin(t *testing.T) {
	b := testkit.NewBackend(t)
	s := signed(b)
	got, _ := talk(t, s, hello, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, call(2, "oshrm_me_get", `{}`))
	if dig(got[1], "result.tools.3.name") == nil || dig(got[2], "result.isError") != true || !strings.Contains(said(got[2]), `"code":"UNAUTHENTICATED"`) || !strings.Contains(said(got[2]), "oshrm login") {
		t.Errorf("没有登录时的说法不对：%v", got)
	}
	// 同一个登录信息里放进令牌，相当于本人在终端登录好了。
	s.Store.(*testkit.Memory).Data = signed(b, "profile:self").Store.(*testkit.Memory).Data
	if got, _ = talk(t, s, call(3, "oshrm_me_get", `{}`)); dig(got[0], "result.isError") != false {
		t.Errorf("登录以后应当能用：%v", got)
	}
}

// TestMCPArguments 参数写错时说明原因，不发请求。没有的工具按协议报错。
func TestMCPArguments(t *testing.T) {
	b := testkit.NewBackend(t)
	s := signed(b, "profile:self", "org:read")
	for _, args := range []string{`{"page":0}`, `{"pageSize":101}`, `{"page":"2"}`, `{"page":1.5}`, `{"userId":7}`, `[1]`, `"x"`} {
		got, _ := talk(t, s, call(1, "oshrm_org_list", args))
		if dig(got[0], "result.isError") != true || !strings.Contains(said(got[0]), `"code":"VALIDATION"`) {
			t.Errorf("%s 应当拒绝：%v", args, got[0])
		}
	}
	// 不在清单里的工具，和不能翻页的工具写了页数。
	got, _ := talk(t, s, call(1, "oshrm_approve", `{}`), call(2, "oshrm_me_get", `{"page":1}`))
	byID := map[float64]map[string]any{got[0]["id"].(float64): got[0], got[1]["id"].(float64): got[1]}
	if dig(byID[1], "error.code") != -32602.0 || dig(byID[2], "result.isError") != true || len(b.Seen()) != 0 {
		t.Errorf("得到 %v，请求 %v", got, b.Seen())
	}
}

// badLines 每一行坏输入和它应得的错误码。
func badLines() map[string]float64 {
	// 依次是：坏 JSON、不是对象、版本号不对、编号为空、编号不是文字或数字、空的一批、没有的方法、参数不是对象、过长。
	return map[string]float64{`{坏了`: -32700, `"x"`: -32600, `{"jsonrpc":"1.0","id":1,"method":"ping"}`: -32600, `{"jsonrpc":"2.0","id":null,"method":"ping"}`: -32600,
		`{"jsonrpc":"2.0","id":{},"method":"ping"}`: -32600, `[]`: -32600, `{"jsonrpc":"2.0","id":1,"method":"resources/list"}`: -32601,
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":[]}`: -32602, `{"jsonrpc":"2.0","id":1,"method":"ping","x":"` + strings.Repeat("x", 2<<20) + `"}`: -32600}
}

// TestMCPBadInput 坏输入各有固定错误码，而且不影响后面的请求。
func TestMCPBadInput(t *testing.T) {
	for line, code := range badLines() {
		got, _ := talk(t, signed(testkit.NewBackend(t)), hello, line, "", `{"jsonrpc":"2.0","id":9,"method":"ping"}`)
		// 记下出现过的错误码，以及后面的请求有没有回答。
		codes, alive := map[any]bool{}, false
		// 回答的先后不固定，所以按内容找。
		for _, one := range got[1:] {
			codes[dig(one, "error.code")] = true
			alive = alive || one["id"] == 9.0 && one["result"] != nil
		}
		// 一共三条：握手、报错、后面那个请求的回答。
		if len(got) != 3 || !codes[code] || !alive {
			t.Errorf("%.60s 得到 %v", line, got)
		}
	}
}

// TestMCPSilent 不认识的通知和对方的回答都不用理会。
func TestMCPSilent(t *testing.T) {
	got, _ := talk(t, signed(testkit.NewBackend(t)), `{"jsonrpc":"2.0","method":"whatever"}`, `{"jsonrpc":"2.0","id":1,"result":{}}`)
	if len(got) != 0 {
		t.Errorf("不应回答：%v", got)
	}
}

// TestMCPBatch 只有 2025-03-26 这一版能一次发多条，其他版本拒绝。
func TestMCPBatch(t *testing.T) {
	lines := `[{"jsonrpc":"2.0","id":1,"method":"ping"},{"jsonrpc":"2.0","method":"whatever"},{"jsonrpc":"2.0","id":2,"method":"tools/list"}]`
	var out strings.Builder
	in := strings.NewReader(strings.Replace(hello, "2025-11-25", "2025-03-26", 1) + "\n" + lines + "\n")
	if err := Serve(context.Background(), in, &out, Server{Service: signed(testkit.NewBackend(t)), Log: io.Discard}); err != nil {
		t.Fatal(err)
	}
	// 第一行是握手，第二行是合在一起的回答。
	var got []map[string]any
	if json.Unmarshal([]byte(strings.Split(out.String(), "\n")[1]), &got) != nil || len(got) != 2 {
		t.Errorf("应当一行回答两条：%s", out.String())
	}
	if one, _ := talk(t, signed(testkit.NewBackend(t)), hello, lines); dig(one[1], "error.code") != -32600.0 {
		t.Errorf("其他版本应当拒绝：%v", one)
	}
}

// stuck 返回一个收到查询就不回答的后端，arrived 表示查询到了，gone 表示对方放弃了。
func stuck(t *testing.T) (b *testkit.Backend, arrived, gone chan bool) {
	b, arrived, gone = testkit.NewBackend(t), make(chan bool), make(chan bool)
	b.Hook = func(_ http.ResponseWriter, r *http.Request) bool {
		arrived <- true
		<-r.Context().Done()
		close(gone)
		return true
	}
	return b, arrived, gone
}

// live 启动一个可以边写边读的服务。
func live(s hr.Service) (feed io.WriteCloser, out io.Reader) {
	in, feed := io.Pipe()
	out, back := io.Pipe()
	// 服务结束时关闭输出，读的一方就知道没有了。
	go func() {
		_ = Serve(context.Background(), in, back, Server{Service: s, Log: io.Discard})
		back.Close()
	}()
	return feed, out
}

// TestMCPCancel 取消以后立刻停下，不再回答，也不影响同时进行的其他请求。
func TestMCPCancel(t *testing.T) {
	b, arrived, gone := stuck(t)
	feed, out := live(signed(b, "profile:self"))
	fmt.Fprintln(feed, call(1, "oshrm_me_get", `{}`))
	<-arrived
	lines := bufio.NewScanner(out)
	// 查询还没结束时，别的请求照样有回答。
	fmt.Fprintln(feed, hello)
	if !lines.Scan() || !strings.Contains(lines.Text(), "serverInfo") {
		t.Fatalf("查询期间没有回答别的请求：%s", lines.Text())
	}
	fmt.Fprintln(feed, `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":1}}`)
	<-gone
	feed.Close()
	if lines.Scan() {
		t.Errorf("取消以后不应再回答：%s", lines.Text())
	}
}
