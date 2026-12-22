// 草稿暂存与作废只用合成修订行验证纯判定：被拒时不返回可写版本、不改动原稿，也到不了条件更新。
package perstore

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
)

// perDraftNow 是合成行与服务端共用的固定服务时刻，不读取系统时钟。
var perDraftNow = time.Date(2026, 12, 21, 9, 30, 0, 0, time.UTC)

const (
	// perDraftOriginal 是缺件原稿的表单对象。
	perDraftOriginal = `{"name":"张三"}`
	// perDraftSaved 是暂存后写入的表单对象。
	perDraftSaved = `{"name":"张三","entryDate":"2026-12-01"}`
)

// perDraftActor 是草稿的原经办人：成员 7、身份绑定 11、自然人 P7。
func perDraftActor() flow.Actor {
	return flow.Actor{MemberID: 7, BindingID: 11, PersonKey: "P7"}
}

// perDraftRow 造一行已落库的建档表单草稿：修订 1、版本 3，原稿缺件。
func perDraftRow() *ent.HcmRevision {
	row := &ent.HcmRevision{
		ID: 9, TenantID: 1, BookID: 1, CaseID: 5, RevisionNo: 1, Version: 3,
		OwnerMemberID: 7, OwnerBindingID: 11, FormKey: "entry", FormVersion: "1",
		ApprovalState: "DRAFT", UpdatedAt: perDraftNow.Add(-time.Hour),
	}
	perDraftLoad(row, perDraftOriginal)
	return row
}

// perDraftLoad 把表单对象写进合成行的载荷。模块语言版本仍是 go1.25，手写文件不能直接点名载荷类型，
// 因此借行内字段自身的类型复制字节；零容量保证不共用底层数组。
func perDraftLoad(row *ent.HcmRevision, payload string) {
	row.Payload = append(row.Payload[:0:0], payload...)
}

// perDraftEdit 造原经办人持该行当前版本发出的一次合法暂存。
func perDraftEdit() DraftEdit {
	return DraftEdit{
		Actor: perDraftActor(), OwnerKey: "P7", Action: "SAVE", Number: 1, Version: 3,
		Payload: []byte(perDraftSaved), Now: perDraftNow,
	}
}

// perDraftState 是原稿中会被暂存或作废改动的字段快照。
type perDraftState struct {
	version int64     // 旧版本
	state   string    // 审批状态
	payload string    // 表单对象
	updated time.Time // 更新时间
}

// perDraftSnapshot 取会被条件更新改动的字段；空行取零值，便于同一条断言覆盖空行场景。
func perDraftSnapshot(row *ent.HcmRevision) perDraftState {
	if row == nil {
		return perDraftState{}
	}
	return perDraftState{row.Version, row.ApprovalState, string(row.Payload), row.UpdatedAt}
}

// perDraftCheckNext 按完整结构比对成功的判定：修订 1 推进到版本 4，除状态外不得带出提交人、待办、冻结依据或原因。
func perDraftCheckNext(t *testing.T, next flow.Revision, err error, state string) {
	t.Helper()
	want := flow.Revision{Number: 1, Version: 4, State: state, Owner: perDraftActor()}
	if err != nil || next != want {
		t.Fatalf("判定结果不符：得 (%+v, %v)，望 %+v", next, err, want)
	}
}

// perDraftRefuse 断言编辑被指定原因拒绝：不返回可写版本、不改动原稿，
// 且未提供客户端的 Save 在触达数据库前以同一原因拒绝。
func perDraftRefuse(t *testing.T, row *ent.HcmRevision, edit DraftEdit, want error) {
	t.Helper()
	before := perDraftSnapshot(row)
	next, err := edit.Next(row)
	if !errors.Is(err, want) || next != (flow.Revision{}) {
		t.Fatalf("Next 期望 %v 且无版本，得 (%+v, %v)", want, next, err)
	}
	// 相同拒绝也必须在访问数据库前生效。
	if saved, err := edit.Save(context.Background(), nil, row); !errors.Is(err, want) || saved != nil {
		t.Fatalf("Save 期望 %v 且无行，得 (%v, %v)", want, saved, err)
	}
	if perDraftSnapshot(row) != before {
		t.Fatalf("被拒的编辑改动了原稿：%+v", row)
	}
}

// perDraftCase 描述一类被拒绝的编辑：对合成原稿和请求的改动，以及期望的流程原因。
type perDraftCase struct {
	name string                    // 场景
	row  func(*ent.HcmRevision)    // 对原稿的改动，空表示原样
	edit func(DraftEdit) DraftEdit // 对请求的改动，空表示原样
	want error                     // 期望的流程原因
}

// runPERDraftReject 逐场景应用对原稿和请求的改动后断言拒绝。
func runPERDraftReject(t *testing.T, cases []perDraftCase) {
	for _, tc := range cases {
		row, edit := perDraftRow(), perDraftEdit()
		if tc.row != nil {
			tc.row(row)
		}
		if tc.edit != nil {
			edit = tc.edit(edit)
		}
		t.Run(tc.name, func(t *testing.T) { perDraftRefuse(t, row, edit, tc.want) })
	}
}

// 暂存缺件草稿只推进一个行版本：修订号、经办人和草稿状态不变，不产生待办和冻结依据，也不改动原稿。
func TestPERDraftEditSaveAdvancesVersion(t *testing.T) {
	row, edit := perDraftRow(), perDraftEdit()
	before := perDraftSnapshot(row)
	next, err := edit.Next(row)
	perDraftCheckNext(t, next, err, "DRAFT")
	if perDraftSnapshot(row) != before {
		t.Fatalf("纯判定改动了原稿：%+v", row)
	}
	// 同一行依次暂存，版本逐次递增。
	for want := int64(4); want <= 6; want++ {
		edit := perDraftEdit()
		edit.Version = row.Version
		if next, err = edit.Next(row); err != nil || next.Version != want {
			t.Fatalf("版本 %d 的暂存不符：(%+v, %v)", row.Version, next, err)
		}
		row.Version = next.Version
	}
}

// 作废关闭草稿并同样推进一个行版本；请求携带的载荷被忽略，不要求是 JSON 对象。
func TestPERDraftEditVoidClosesDraft(t *testing.T) {
	row, edit := perDraftRow(), perDraftEdit()
	before := perDraftSnapshot(row)
	edit.Action, edit.Payload = "VOID", []byte("不是 JSON")
	next, err := edit.Next(row)
	perDraftCheckNext(t, next, err, "VOID")
	if perDraftSnapshot(row) != before {
		t.Fatalf("纯判定改动了原稿：%+v", row)
	}
}

// 两窗口基于同一版本编辑：先到的一方落库后行已到版本 4，后到的一方仍持版本 3，暂存和作废都必须冲突。
func TestPERDraftEditStaleWindowRejected(t *testing.T) {
	row, first := perDraftRow(), perDraftEdit()
	if _, err := first.Next(row); err != nil {
		t.Fatalf("先到的窗口应可暂存：%v", err)
	}
	// 先到的窗口已按判定结果落库：版本 4 和它的表单对象。
	row.Version = 4
	perDraftLoad(row, perDraftSaved)
	kept := perDraftSnapshot(row)
	for _, action := range []string{"SAVE", "VOID"} {
		stale := perDraftEdit()
		stale.Action = action
		perDraftRefuse(t, row, stale, flow.ErrConflict)
	}
	// 冲突之后原稿仍是先到窗口的内容。
	if perDraftSnapshot(row) != kept {
		t.Fatalf("冲突后应保留先到窗口的原稿：%+v", row)
	}
	perDraftResume(t, row)
}

// perDraftResume 断言重新读到版本 4 之后才能继续暂存，说明冲突确因旧版本而非其他条件。
func perDraftResume(t *testing.T, row *ent.HcmRevision) {
	t.Helper()
	edit := perDraftEdit()
	edit.Version = row.Version
	next, err := edit.Next(row)
	if err != nil || next.Version != 5 {
		t.Fatalf("刷新版本后应可暂存，得 (%+v, %v)", next, err)
	}
}

// 原单改版后旧修订已不是草稿：持旧修订号，或直接拿到旧修订行，都不能继续办理。
func TestPERDraftEditOldRevisionRejected(t *testing.T) {
	// 页面仍持修订 1，而原单已改版：当前草稿是修订 2 的版本 1。
	row := perDraftRow()
	row.RevisionNo, row.Version = 2, 1
	edit := perDraftEdit()
	edit.Version = 1
	perDraftRefuse(t, row, edit, flow.ErrConflict)
	// 即便直接拿到旧修订行，它已退回而非草稿，同样拒绝。
	old := perDraftRow()
	old.ApprovalState = "RETURNED"
	edit = perDraftEdit()
	edit.Action = "VOID"
	perDraftRefuse(t, old, edit, flow.ErrState)
}

// 持旧版本、超前版本或其他业务修订号的请求一律冲突，零值和负值同样不能当作版本或修订号。
func TestPERDraftEditMismatchRejected(t *testing.T) {
	runPERDraftReject(t, []perDraftCase{
		{"旧版本", nil, func(e DraftEdit) DraftEdit { e.Version = 2; return e }, flow.ErrConflict},
		{"超前版本", nil, func(e DraftEdit) DraftEdit { e.Version = 4; return e }, flow.ErrConflict},
		{"零版本", nil, func(e DraftEdit) DraftEdit { e.Version = 0; return e }, flow.ErrConflict},
		{"负版本", nil, func(e DraftEdit) DraftEdit { e.Version = -1; return e }, flow.ErrConflict},
		{"其他修订号", nil, func(e DraftEdit) DraftEdit { e.Number = 2; return e }, flow.ErrConflict},
		{"零修订号", nil, func(e DraftEdit) DraftEdit { e.Number = 0; return e }, flow.ErrConflict},
		{"负修订号", nil, func(e DraftEdit) DraftEdit { e.Number = -1; return e }, flow.ErrConflict},
	})
}

// 换绑、错人、自然人键不符或身份为空都不能沿用原经办资格。
func TestPERDraftEditOwnerRejected(t *testing.T) {
	runPERDraftReject(t, []perDraftCase{
		{"成员换绑新身份", nil, func(e DraftEdit) DraftEdit { e.Actor.BindingID = 12; return e }, flow.ErrForbidden},
		{"成员换绑更早身份", nil, func(e DraftEdit) DraftEdit { e.Actor.BindingID = 10; return e }, flow.ErrForbidden},
		{"他人成员", nil, func(e DraftEdit) DraftEdit { e.Actor.MemberID = 8; return e }, flow.ErrForbidden},
		{"同一成员绑定到另一自然人", nil, func(e DraftEdit) DraftEdit { e.Actor.PersonKey = "P8"; return e }, flow.ErrForbidden},
		{"服务端原始自然人键不同", nil, func(e DraftEdit) DraftEdit { e.OwnerKey = "P8"; return e }, flow.ErrForbidden},
		// 不完整的原人信息不能通过。
		{"原始自然人键为空", nil, func(e DraftEdit) DraftEdit { e.OwnerKey = ""; return e }, flow.ErrForbidden},
		{"原始自然人键带空白", nil, func(e DraftEdit) DraftEdit { e.OwnerKey = " P7"; return e }, flow.ErrForbidden},
		{"自然人键两侧同为空白值", nil, func(e DraftEdit) DraftEdit { e.Actor.PersonKey, e.OwnerKey = " P7", " P7"; return e }, flow.ErrForbidden},
		{"操作者身份为空", nil, func(e DraftEdit) DraftEdit { e.Actor = flow.Actor{}; return e }, flow.ErrForbidden},
		{"行内经办是他人", func(r *ent.HcmRevision) { r.OwnerMemberID = 8 }, nil, flow.ErrForbidden},
		{"行内经办身份不同", func(r *ent.HcmRevision) { r.OwnerBindingID = 12 }, nil, flow.ErrForbidden},
		{"行内经办身份为空", func(r *ent.HcmRevision) { r.OwnerBindingID = 0 }, nil, flow.ErrForbidden},
		{"行内成员号为负且截断后同值", func(r *ent.HcmRevision) { r.OwnerMemberID = -1 }, func(e DraftEdit) DraftEdit { e.Actor.MemberID = math.MaxUint32; return e }, flow.ErrForbidden},
		{"行内成员号超出平台范围", func(r *ent.HcmRevision) { r.OwnerMemberID = 1<<32 + 7 }, nil, flow.ErrForbidden},
	})
}

// 作废后的原单不能继续暂存或再次作废；其他非草稿状态同样不可编辑，含固定流程本可由提交人撤回的待审状态。
func TestPERDraftEditVoidedRejected(t *testing.T) {
	states := []string{"VOID", "PENDING", "BLOCKED", "RETURNED", "APPROVED", "WITHDRAWN", ""}
	for _, state := range states {
		for _, action := range []string{"SAVE", "VOID", "WITHDRAW", "SUBMIT"} {
			// 作废后继续编辑是典型场景；其余非草稿状态不得经暂存、作废、撤回或送审改动。
			t.Run(state+"/"+action, func(t *testing.T) {
				row, edit := perDraftRow(), perDraftEdit()
				row.ApprovalState, edit.Action = state, action
				perDraftRefuse(t, row, edit, flow.ErrState)
			})
		}
	}
}

// perDraftLimit 是一组版本或修订号越界的合成输入。
type perDraftLimit struct {
	name    string // 场景
	version int64  // 行内版本，请求持同一版本
	number  int32  // 业务修订号，请求持同一修订号
}

// 版本到上限、版本或修订号不是正数时按无效输入拒绝，不得溢出回绕。
func TestPERDraftEditOverflowRejected(t *testing.T) {
	limits := []perDraftLimit{
		{"版本达上限", math.MaxInt64, 1},
		{"版本为零", 0, 1},
		{"版本为负", -1, 1},
		{"修订号为零", 3, 0},
		{"修订号为负", 3, -1},
	}
	// 逐项验证暂存和作废的边界。
	for _, limit := range limits {
		for _, action := range []string{"SAVE", "VOID"} {
			row, edit := perDraftRow(), perDraftEdit()
			row.Version, row.RevisionNo = limit.version, limit.number
			edit.Version, edit.Number, edit.Action = limit.version, limit.number, action
			t.Run(limit.name+"/"+action, func(t *testing.T) { perDraftRefuse(t, row, edit, flow.ErrInvalid) })
		}
	}
}

// 只接受 SAVE 和 VOID：送审另有独立入口，其余动作以及大小写、空白不同的写法同样拒绝。
func TestPERDraftEditIllegalActionRejected(t *testing.T) {
	for _, action := range []string{"", "SUBMIT", "submit", "Save", "APPROVE", "WITHDRAW", "REVISE", " SAVE", "VOID ", "VOID\n"} {
		row, edit := perDraftRow(), perDraftEdit()
		edit.Action = action
		t.Run(action, func(t *testing.T) { perDraftRefuse(t, row, edit, flow.ErrState) })
	}
}

// 只接受建档表单 entry 第一版；授权目录项 per.entry 不是表单键，其他表单或版本一律无效。
func TestPERDraftEditForeignFormRejected(t *testing.T) {
	forms := [][2]string{
		{"per.entry", "1"}, {"PER.entry", "1"}, {"entries", "1"}, {"entry ", "1"}, {"", "1"},
		{"entry", "2"}, {"entry", "01"}, {"entry", "1.0"}, {"entry", "10"}, {"entry", ""},
	}
	for _, form := range forms {
		for _, action := range []string{"SAVE", "VOID"} {
			row, edit := perDraftRow(), perDraftEdit()
			row.FormKey, row.FormVersion, edit.Action = form[0], form[1], action
			t.Run(form[0]+"/"+form[1]+"/"+action, func(t *testing.T) { perDraftRefuse(t, row, edit, flow.ErrInvalid) })
		}
	}
}

// 未落库或缺少修订、企业、账套标识的行没有可条件更新的目标，按无效输入拒绝且不发生空指针。
func TestPERDraftEditUnstoredRowRejected(t *testing.T) {
	perDraftRefuse(t, nil, perDraftEdit(), flow.ErrInvalid)
	for _, drop := range []func(*ent.HcmRevision){
		func(r *ent.HcmRevision) { r.ID = 0 },
		func(r *ent.HcmRevision) { r.TenantID = 0 },
		func(r *ent.HcmRevision) { r.BookID = 0 },
		func(r *ent.HcmRevision) { r.CaseID = 0 },
	} {
		row := perDraftRow()
		drop(row)
		perDraftRefuse(t, row, perDraftEdit(), flow.ErrInvalid)
	}
}

// 暂存只接受至少含一个成员的 JSON 对象：空值、数组、标量、空对象、null 和非法 JSON 均不能覆盖原稿。
func TestPERDraftEditSavePayloadObject(t *testing.T) {
	bad := [][]byte{nil, []byte(""), []byte(" "), []byte("{}"), []byte("{ }"), []byte("[]"), []byte("[1]"), []byte("null"),
		[]byte(`"张三"`), []byte("1"), []byte("true"), []byte(`{"a":1}x`), []byte(`{"a":`), []byte(`{a:1}`), []byte(`{"a":1,}`)}
	good := []string{`{"name":"张三"}`, " {\"name\" : \"张三\"} ", `{"a":{"b":[1,2]}}`, `{"a":null}`}
	for _, payload := range bad {
		row, edit := perDraftRow(), perDraftEdit()
		edit.Payload = payload
		t.Run(string(payload), func(t *testing.T) { perDraftRefuse(t, row, edit, flow.ErrInvalid) })
	}
	// 核对允许保存的文本对象。
	for _, payload := range good {
		row, edit := perDraftRow(), perDraftEdit()
		edit.Payload = []byte(payload)
		if next, err := edit.Next(row); err != nil || next.Version != 4 {
			t.Fatalf("对象 %q 应可暂存，得 (%+v, %v)", payload, next, err)
		}
	}
}

// 服务端时刻为零时不能把零值时间写入更新时间，暂存和作废都拒绝。
func TestPERDraftEditRequiresClock(t *testing.T) {
	for _, action := range []string{"SAVE", "VOID"} {
		row, edit := perDraftRow(), perDraftEdit()
		edit.Action, edit.Now = action, time.Time{}
		t.Run(action, func(t *testing.T) { perDraftRefuse(t, row, edit, flow.ErrInvalid) })
	}
}

// Save 未提供客户端时在触达数据库前按无效输入拒绝，不返回行也不发生空指针。
func TestPERDraftEditSaveNeedsClient(t *testing.T) {
	saved, err := perDraftEdit().Save(context.Background(), nil, perDraftRow())
	if !errors.Is(err, flow.ErrInvalid) || saved != nil {
		t.Fatalf("缺客户端应拒绝，得 (%v, %v)", saved, err)
	}
}
