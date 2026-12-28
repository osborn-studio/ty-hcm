// 人工入职草稿只写本人原单与未冻结修订，不能产生正式人事数据。
package server_test

import (
	"crypto/rand"
	"slices"
	"testing"

	"go-wind-admin/pkg/entgo/viewer"
)

// draftPath 入职草稿的独立受控路径。
const draftPath = "enterprise-personnel/drafts/"

// draftEnv 配置真实授予的一店经办与独立核准来源。
func draftEnv(t *testing.T) *matchEnv {
	t.Helper()
	return draftPermissions(t, false)
}

// draftPermissions 场景仅在独立的核准目录追加本次需要的字段。
func draftPermissions(t *testing.T, notes bool, actions ...string) *matchEnv {
	t.Helper()
	f := personnelFixture(t, func(items []object) []object { return draftItems(items, notes) })
	return entryFixture(t, f, actions...)
}

// entryFixture 复用原经办人授权和独立来源，审批样本另行提供审批目录。
func entryFixture(t *testing.T, f *fixture, actions ...string) *matchEnv {
	t.Helper()
	return entryAt(t, f, "S1", actions...)
}

// entryAt 启用组织历史后直接使用真实门店稳定号。
func entryAt(t *testing.T, f *fixture, store string, actions ...string) *matchEnv {
	t.Helper()
	id, login := bindEditor(t, f)
	perDirect(t, f, id, "entry")
	for _, action := range actions {
		perDirect(t, f, id, action)
	}
	// 本地目录只存合成来源。
	dir := t.TempDir()
	t.Setenv("PLAT_PER_SOURCE_DIR", dir)
	book := f.db.Client.HcmBook.Query().OnlyX(viewer.NewSystemViewerContext(t.Context()))
	m := &matchEnv{store, f, perLoginHTTP(t, f, login), book, dir}
	m.matchRule(t)
	m.approve(t, "row-a", sourceRow())
	return m
}

// draftCreate 只提供已批准的人工来源，允许到岗日、岗位及材料待补。
func draftCreate() object {
	q := matchRequest()
	q["origin"], q["requestId"] = "MANUAL", rand.Text()
	return q
}

// TestPERDraftCreate 缺件可回读段号，不能建立人员、永久号或待办。
func TestPERDraftCreate(t *testing.T) {
	m := draftEnv(t)
	got := m.reader.call(t, draftPath+"create", draftCreate(), 200)
	if got["state"] != "DRAFT" || got["version"] != "1" || got["revisionNo"] != "1" || got["segmentNo"] == nil || got["segmentNo"] == "" {
		t.Fatal("未保留首版草稿及其预留段号")
	}
	// 以数据库行数验证副作用。
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := m.db.Client
	if db.HcmCase.Query().CountX(ctx) != 1 || db.HcmRevision.Query().CountX(ctx) != 1 {
		t.Fatal("原单或修订落库异常")
	}
	if db.HcmPerPerson.Query().CountX(ctx) != 0 || db.HcmPerCounter.Query().CountX(ctx) != 0 {
		t.Fatal("草稿生成正式人员或占用永久号")
	}
}

// draftTarget 原单引用和修订在客户端始终保持文本。
func draftTarget(got object) object {
	q := matchRequest()
	q["revisionId"], q["revisionNo"], q["expectedVersion"] = got["revisionId"], got["revisionNo"], got["version"]
	return q
}

// TestPERDraftPreview 预览和读取只回查本人当前有效的修订，不能写入待办及受理。
func TestPERDraftPreview(t *testing.T) {
	m := draftEnv(t)
	saved := m.reader.call(t, draftPath+"create", draftCreate(), 200)
	ctx := viewer.NewSystemViewerContext(t.Context())
	db := m.db.Client
	before := db.HcmCommand.Query().CountX(ctx)
	for _, action := range []string{"read", "preview"} {
		got := m.reader.call(t, draftPath+action, draftTarget(saved), 200)
		if got["segmentNo"] != saved["segmentNo"] || got["version"] != "1" || got["missing"] == nil {
			t.Fatal("未返回原段号及具体缺口")
		}
	}
	// 核对实际修订、受理号、待办与名额。
	if db.HcmRevision.Query().OnlyX(ctx).Version != 1 || db.HcmCommand.Query().CountX(ctx) != before || db.HcmTask.Query().CountX(ctx) != 0 || db.HcmPerSeat.Query().CountX(ctx) != 0 {
		t.Fatal("预览改变数据库")
	}
}

// TestPERDraftReplay 原请求重发必须返回原段号和原单，不能再次创建。
func TestPERDraftReplay(t *testing.T) {
	m := draftEnv(t)
	q := draftCreate()
	a := m.reader.call(t, draftPath+"create", q, 200)
	b := m.reader.call(t, draftPath+"create", q, 200)
	if a["revisionId"] != b["revisionId"] || a["segmentNo"] != b["segmentNo"] {
		t.Fatal("重放产生第二份原单")
	}
	// 同一请求号不能换成另一份核准来源。
	m.approve(t, "row-b", sourceRow())
	q["sourceKey"] = "row-b"
	m.reader.call(t, draftPath+"create", q, 409)
	ctx := viewer.NewSystemViewerContext(t.Context())
	if m.db.Client.HcmCase.Query().CountX(ctx) != 1 {
		t.Fatal("冲突后仍有多张单据")
	}
}

// draftSave 携带独立请求号、原修订、行版本、准确允许字段。
func draftSave(got object, field, value string) object {
	q := draftTarget(got)
	q["requestId"], q["updateMask"], q["data"] = rand.Text(), field, object{field: value}
	return q
}

// TestPERDraftContract 未开放的招聘来源、隐藏字段、掩码外字段及非法请求号不能写入。
func TestPERDraftContract(t *testing.T) {
	m := draftEnv(t)
	for key, value := range (object{"origin": "OFFER", "owner": "other", "revisionId": "5", "staffNo": "0007", "requestId": "has space", "data": object{"staffNo": "0007"}}) {
		t.Run(key, func(t *testing.T) {
			q := draftCreate()
			q[key] = value
			m.reader.call(t, draftPath+"create", q, 400)
		})
	}
	// 防止掩码绕过和对来源、权限的客户端覆盖。
	m.reader.call(t, draftPath+"create?sourceKey=row-a", draftCreate(), 400)
	if m.db.Client.HcmCase.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 0 {
		t.Fatal("非法输入产生原单")
	}
}

// TestPERDraftSave 两窗口持有同一版，后到者不能静默改写已保存内容。
func TestPERDraftSave(t *testing.T) {
	m := draftEnv(t)
	got := m.reader.call(t, draftPath+"create", draftCreate(), 200)
	first := draftSave(got, "staffNo", "0007")
	second := draftSave(got, "staffNo", "0009")
	saved := m.reader.call(t, draftPath+"save", first, 200)
	if saved["version"] != "2" || saved["segmentNo"] != got["segmentNo"] {
		t.Fatal("更新版本或段号不正确")
	}
	m.reader.call(t, draftPath+"save", second, 409)
	// 掩码外资料须保持原样。
	q := draftSave(saved, "arrivalDate", "2028-02-29")
	next := m.reader.call(t, draftPath+"save", q, 200)
	out := m.reader.call(t, draftPath+"read", draftTarget(next), 200)
	if out["data"].(object)["staffNo"] != "0007" || out["data"].(object)["arrivalDate"] != "2028-02-29" {
		t.Fatal("部分更新覆盖原稿或日期错误")
	}
}

// draftItems 工号与任职条件已获批，原件另行授权。
func draftItems(items []object, notes bool) []object {
	// 目录还可追加代录等动作，草稿写项只授给本人事经办入口。
	entry := items[slices.IndexFunc(items, func(row object) bool { return row["id"] == "per.entry" })]
	f := entry["profile"].(object)["fields"].(object)
	for _, field := range []string{"arrivalDate", "employerKey", "relation", "worksiteKey", "positionKey", "payGroup", "quotaKey", "occupancyKey"} {
		f[field] = []string{"write"}
	}
	if notes {
		f["note"] = []string{"write"}
	}
	// 两项权限互不推定。
	for _, pair := range [][2]string{{"upload", "write"}, {"download", "original"}} {
		profile := object{"fields": object{"material": []string{pair[1]}}, "states": []string{"DRAFT"}}
		items = append(items, object{"id": "per." + pair[0], "resource": "personnel", "action": pair[0], "name": "材料" + pair[0], "objects": entry["objects"], "profile": profile})
	}
	return items
}

// TestPERDraftFields 未授权字段、格式错误、错掩码均须拒绝且不改变原稿。
func TestPERDraftFields(t *testing.T) {
	m := draftEnv(t)
	got := m.reader.call(t, draftPath+"create", draftCreate(), 200)
	m.reader.call(t, draftPath+"save", draftSave(got, "note", "禁止写入"), 403)
	m.reader.call(t, draftPath+"save", draftSave(got, "arrivalDate", "2028-02-30"), 400)
	m.reader.call(t, draftPath+"save", draftSave(got, "staffNo", "***07"), 400)
	q := draftSave(got, "staffNo", "0007")
	q["data"].(object)["note"] = "其他字段"
	m.reader.call(t, draftPath+"save", q, 400)
	if m.reader.call(t, draftPath+"read", draftTarget(got), 200)["version"] != "1" {
		t.Fatal("拒绝写入后原稿改变")
	}
}

// TestPERDraftVoid 明确确认后原人可作废，旧版本或作废版均不能再次推进。
func TestPERDraftVoid(t *testing.T) {
	m := draftEnv(t)
	got := m.reader.call(t, draftPath+"create", draftCreate(), 200)
	q := draftTarget(got)
	q["requestId"] = rand.Text()
	m.reader.call(t, draftPath+"void", q, 400)
	// 确认放弃是独立操作。
	q["confirm"] = true
	out := m.reader.call(t, draftPath+"void", q, 200)
	if out["state"] != "VOID" || out["version"] != "2" {
		t.Fatal("作废状态或版本不符")
	}
	m.reader.call(t, draftPath+"save", draftSave(out, "staffNo", "0007"), 409)
	m.reader.call(t, draftPath+"void", q, 200)
	if m.db.Client.HcmTask.Query().CountX(viewer.NewSystemViewerContext(t.Context())) != 0 {
		t.Fatal("作废触发待办")
	}
}

// TestPERDraftNote 只改获权的备注，拒绝掩码与未确认清空。
func TestPERDraftNote(t *testing.T) {
	m := draftPermissions(t, true)
	got := m.reader.call(t, draftPath+"create", draftCreate(), 200)
	m.reader.call(t, draftPath+"save", draftSave(got, "note", "***"), 400)
	saved := m.reader.call(t, draftPath+"save", draftSave(got, "note", "携带原件"), 200)
	if saved["data"].(object)["note"] != "携带原件" {
		t.Fatal("备注未保存")
	}
	// 清空另行确认，不能靠空字符串覆盖。
	q := draftTarget(saved)
	q["requestId"], q["clearNote"], q["updateMask"] = rand.Text(), true, "note"
	m.reader.call(t, draftPath+"save", q, 400)
	q["confirm"] = true
	out := m.reader.call(t, draftPath+"save", q, 200)
	if out["data"].(object)["note"] != nil {
		t.Fatalf("确认清空后仍有旧备注，返回值为空字符串=%t", out["data"].(object)["note"] == "")
	}
}
