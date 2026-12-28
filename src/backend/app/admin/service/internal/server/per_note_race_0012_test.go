// 验证同键并发、备注冲突、提交失联换绑及错误响应不带业务内容。
package server_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"maps"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/pkg/entgo/viewer"
)

// TestPER0012IndependentNote 实际主职可见时只有独立备注授权允许修改，不能由写权倒推原文读取。
func TestPER0012IndependentNote(t *testing.T) {
	a, q, _ := fieldRoster(t, "handle")
	material62(t, a)
	perDirect(t, a.fixture, payrollReaderID(t, a), "roster")
	perDirect(t, a.fixture, a.account, "note")
	page := rosterQuery(t, a.checker, q)
	row := oneRoster(t, page)
	q["snapshot"] = page["snapshot"]
	target := object{"query": q, "key": row["key"]}
	in := object{"target": target, "expectedVersion": row["version"], "requestId": rand.Text(), "updateMask": "note", "note": "单独核准"}
	saved := a.checker.call(t, rosterPath+"note", in, 200)
	p := a.db.Client.HcmPerPerson.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	// 原文由另一位持有独立查阅授权的人从密封工作版本读取。
	read := oneRoster(t, rosterQuery(t, a.reader, object{"day": q["day"]}))
	if p.Note != nil || p.Version != 1 || read["note"] != "单独核准" || saved["note"] != "" || saved["version"] != "1" {
		t.Fatal("独立写权限未生效或获写即泄露原值")
	}
}

// TestPER0012ConcurrentNotes 相同请求重放或同时提交不同备注，均只产生一份事实和一条受理。
func TestPER0012ConcurrentNotes(t *testing.T) {
	for _, same := range []bool{true, false} {
		a, spec := liveRoster(t)
		first := noteInput(t, a, spec["arrivalDate"])
		second := maps.Clone(first)
		want := []int{200, 200}
		if !same {
			second["requestId"], second["note"], want = rand.Text(), "另一次提交", []int{200, 409}
		}
		// 同一旧快照、同一旧版本，真实回环通过不同连接送入。
		if codes := raceNotes0012(a.reader, first, second); !slices.Equal(codes, want) {
			t.Fatalf("同键 %t，期望 %v 实得 %v", same, want, codes)
		}
		verifyNote0012(t, a, first, second)
	}
}

// raceNotes0012 两个请求到达同一屏障后并行发出。
func raceNotes0012(f *fixture, first, second object) []int {
	srv := httptest.NewServer(f.http)
	defer srv.Close()
	// 每个连接独立收取协议响应。
	start, results := make(chan struct{}), make(chan int, 2)
	for _, in := range []object{first, second} {
		go func() {
			<-start
			status, _ := personnelPost(srv, f.token, rosterPath+"note", in)
			results <- status
		}()
	}
	// 排序后比较两次独立的 HTTP 结果，不预设哪个窗口获胜。
	close(start)
	codes := []int{<-results, <-results}
	slices.Sort(codes)
	return codes
}

// soleNote12 工作首版独立存储，后续拒绝不会新增工作版或推进人员版。
func soleNote12(t *testing.T, a *approvalEnv) *ent.HcmPerNote {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	p := db.HcmPerPerson.Query().OnlyX(ctx)
	n := db.HcmPerNote.Query().OnlyX(ctx)
	if p.Version != 1 || p.Note != nil || n.Edition != 1 || n.SecretID == nil {
		t.Fatal("人员行被覆盖或工作备注未密封为独立首版")
	}
	return n
}

// verifyNote0012 主库只保留获胜者的备注、事件和命令，不保存另一版本。
func verifyNote0012(t *testing.T, a *approvalEnv, first, second object) {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), a.db.Client
	cmd := db.HcmCommand.Query().Where(hcmcommand.ActionCode("PER_NOTE")).OnlyX(ctx)
	event := db.HcmEvent.Query().Where(hcmevent.CommandID(cmd.ID)).OnlyX(ctx)
	// 同键两次内容相同，不同键只按胜出的回执核验。
	values := map[string]any{first["requestId"].(string): first["note"], second["requestId"].(string): second["note"]}
	note := soleNote12(t, a)
	job := db.HcmPerEmployment.Query().OnlyIDX(ctx)
	if note.CommandID != cmd.ID || note.EmploymentID != job || event.ObjectKey != cmd.ObjectKey {
		t.Fatal("原人员、工作备注和受理不符")
	}
	// 原账号可能已换绑，独立查阅人按正常授权核对唯一胜出的密封正文。
	perDirect(t, a.fixture, a.account, "roster")
	day := first["target"].(object)["query"].(object)["day"]
	row := oneRoster(t, rosterQuery(t, a.checker, object{"day": day}))
	if row["note"] != values[cmd.RequestKey] || cmd.ObjectKey != fmt.Sprintf("EMPLOYMENT:%d", job) || cmd.ResultRef != fmt.Sprintf("%s:1", cmd.ObjectKey) {
		t.Fatal("备注、事件和唯一受理对应不上")
	}
}

// TestPER0012RebindLost 真实提交成功后丢失回执，主库重查不能把旧受理交给新绑定。
func TestPER0012RebindLost(t *testing.T) {
	a, spec := liveRoster(t)
	in := noteInput(t, a, spec["arrivalDate"])
	var commits atomic.Int32
	injectPER0010Commit(a.db.Client, lostNoteReceipt12(t, a, &commits))
	out := a.reader.call(t, rosterPath+"note", in, 403)
	noteClosed0012(t, out, in)
	if commits.Load() != 1 {
		t.Fatal("提交未知后重复落库或未产生提交")
	}
	verifyNote0012(t, a, in, in)
}


// lostNoteReceipt12 仅丢弃首次备注提交的回执并换绑；后续独立授权正常提交，不被同一钩子拖入未知结果。
func lostNoteReceipt12(t *testing.T, a *approvalEnv, commits *atomic.Int32) ent.CommitHook {
	return func(next ent.Committer) ent.Committer {
		return ent.CommitFunc(func(ctx context.Context, tx *ent.Tx) error {
			if err := next.Commit(ctx, tx); err != nil {
				return err
			}
			if commits.Add(1) > 1 {
				return nil
			}
			// 复用已有合成换绑，仅更新绑定代次，保持同一账号、同一自然人。
			rebindExportReader(t, a)
			return context.DeadlineExceeded
		})
	}
}

// noteClosed0012 核验序列化后的完整错误对象，不能在元数据或嵌套详情夹带内容。
func noteClosed0012(t *testing.T, out, in object) {
	t.Helper()
	fieldClosed(t, out)
	if out["reason"] != "PER_FORBIDDEN" {
		t.Fatal("换绑后不能继续按旧功能查找行键")
	}
	data, err := json.Marshal(out)
	ensure(t, err)
	// 除业务列以外，拒绝报文也不能包含行键、快照或请求原值。
	target := in["target"].(object)
	for _, key := range []any{target["key"], target["query"].(object)["snapshot"], in["note"], in["requestId"], `"0007"`, "P0007", "合***"} {
		if strings.Contains(string(data), key.(string)) {
			t.Fatal("错误报文包含被拦截的人员或命令信息")
		}
	}
}

// TestPER0010ConcurrentDraft 两个窗口同时发同一建稿请求，命令、修订与回执都应唯一。
func TestPER0010ConcurrentDraft(t *testing.T) {
	m := draftEnv(t)
	srv := httptest.NewServer(m.reader.http)
	defer srv.Close()
	q := draftCreate()
	start, results := make(chan struct{}), make(chan object, 2)
	// 通过两个回环连接共享同一个只读请求体。
	for range 2 {
		go func() {
			<-start
			status, out := draftPost(srv, m.reader.token, "create", q)
			if status != 200 {
				out = nil
			}
			results <- out
		}()
	}
	// 两次都要有成功响应，不接受一份成功与一份重复键故障。
	close(start)
	a, b := <-results, <-results
	checkPER0010Draft(t, m, q, a["state"] == "DRAFT" && a["revisionId"] != nil && a["revisionId"] == b["revisionId"] && b["state"] == "DRAFT")
}
