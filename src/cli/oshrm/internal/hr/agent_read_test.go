// 用后端测试录下的真实返回检查解析，数据全部虚构。后端改了字段，这里和后端的测试都会失败。
package hr

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"reflect"
	"strings"
	"testing"
	"time"

	"oshrm/internal/testkit"
)

// recorded 一个只会照样例回答的本机后端，返回已登录的取数入口。
func recorded(t *testing.T) Service {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := os.ReadFile("testdata/agent-read/" + path.Base(r.URL.Path) + ".json")
		if err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
	}))
	t.Cleanup(srv.Close)
	// 网址和令牌保存在一起，和真实登录后相同。
	raw, err := json.Marshal(Session{Server: srv.URL, Token: testkit.NewBackend(t).Grant(every...)})
	must(t, err)
	return Service{Store: &testkit.Memory{Data: raw}, Channel: "cli", Device: "模拟电脑", Now: time.Now}
}

// readAll 依次运行四项查询，每一项都要成功，列表不能是空的。
func readAll(t *testing.T) map[string]any {
	t.Helper()
	s, got := recorded(t), map[string]any{}
	for _, q := range Queries {
		d := s.Run(context.Background(), q, Page{})
		text(t, d)
		if !d.OK || q.Paged && (d.Meta.Total == nil || *d.Meta.Total == 0 || *d.Meta.HasMore) {
			t.Fatalf("%s 没有读懂：%s", q.Command, d.Encode(false))
		}
		got[q.Command] = d.Data
	}
	return got
}

// TestHRRecorded 四项查询都能读懂后端的真实返回，编号是数字，最上级没有上级编号，false 照写。
func TestHRRecorded(t *testing.T) {
	got, root := readAll(t), int64(1)
	orgs := got["org list"].([]Org)
	if !reflect.DeepEqual(orgs[0], Org{ID: 1, Name: "合成集团", Kind: "集团", Enabled: true}) || !reflect.DeepEqual(orgs[1].ParentID, &root) {
		t.Errorf("组织不对：%+v", orgs)
	}
	if rows := got["position list"].([]Position); rows[0].Code != "P001" || rows[1].Enabled {
		t.Errorf("岗位不对：%+v", rows)
	}
	// 待办的网址由本程序按站内路径拼出。
	todo := got["todo list"].([]Todo)[0]
	if todo.Title != "员工入职" || todo.Kind != "入职" || !strings.HasSuffix(todo.URL, "/#/app/workbench/pending?caseId=1001") {
		t.Errorf("待办不对：%+v", todo)
	}
	if me := got["me"].(Me); !me.Linked || len(me.Jobs) != 1 || me.Jobs[0].Company == "" {
		t.Errorf("本人资料不对：%+v", me)
	}
}

// TestHRRecordedFields 样例里的字段和本程序的字段清单完全相等，待办只多一个站内路径。
func TestHRRecordedFields(t *testing.T) {
	want := map[string]any{"me": Me{}, "todos": todoRow{}, "org-units": Org{}, "positions": Position{}}
	for name, row := range want {
		raw, err := os.ReadFile("testdata/agent-read/" + name + ".json")
		must(t, err)
		var e envelope
		must(t, json.Unmarshal(raw, &e))
		// 列表取第一行来比。
		first := e.Data
		if name != "me" {
			var rows []json.RawMessage
			must(t, json.Unmarshal(e.Data, &rows))
			first = rows[0]
		}
		var got map[string]any
		must(t, json.Unmarshal(first, &got))
		if fields := jsonFields(reflect.TypeOf(row)); !reflect.DeepEqual(keys(got), fields) {
			t.Errorf("%s 的字段不对：%v，应为 %v", name, keys(got), fields)
		}
	}
}

// jsonFields 取类型里登记的字段名，网址由本程序拼出，后端不给。
func jsonFields(kind reflect.Type) map[string]bool {
	out := map[string]bool{}
	for i := range kind.NumField() {
		f := kind.Field(i)
		// 待办那一行把对外字段嵌在里面，一并展开。
		if f.Anonymous {
			for name := range jsonFields(f.Type) {
				out[name] = true
			}
			continue
		}
		out[strings.Split(f.Tag.Get("json"), ",")[0]] = true
	}
	delete(out, "url")
	return out
}
