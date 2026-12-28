// 装配核验复用四十个旧契约的核对工具，逐个检查追加动作及三种真实模式。
package server_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	khttp "github.com/go-kratos/kratos/v2/transport/http"
	admin "go-wind-admin/api/gen/go/admin/service/v1"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// actions66 独立固定已合入的增量服务、动作及唯一路径。
func actions66() map[string]map[string]string {
	return map[string]map[string]string{
		"PersonnelStewards":   {"stewards/read": "ReadStewards", "stewards/set": "SetStewards"},
		"PersonnelFields":     {"read": "ReadFieldMatrix", "preview": "PreviewFieldMatrix", "save": "SaveFieldMatrix", "history": "FieldHistory", "notices": "FieldNotices"},
		"PersonnelEntry":      {"list": "ListMyEntries", "status": "ReadMyEntryStatus"},
		"PersonnelReissue":    {"reopen": "ReissueEntry"},
		"PersonnelOpening":    {"preview": "PreviewOpening", "submit": "SubmitOpening", "review": "ReviewOpening"},
		"PersonnelMove":       {"moves/create": "CreatePersonnelMove", "moves/pay": "ReadPersonnelMovePay"},
		"PersonnelAssignment": {"assignments/create": "CreatePersonnelAssignment", "assignments/end/preview": "PreviewPersonnelAssignmentEnd", "assignments/end": "CreatePersonnelAssignmentEnd"},
		"PersonnelRelation":   {"relations/create": "CreatePersonnelRelation"},
		"PersonnelLegacy":     {"receipt": "ReadLegacyReceipt"},
		"PersonnelExit":       {"exits/issue": "IssuePersonnelExit"},
		"PersonnelRecords":    {"open": "OpenPersonnelRecordPair", "inspect": "InspectPersonnelRecordPair", "identity": "ReadPersonnelRecordIdentity", "review": "ReviewPersonnelRecordPair"},
	}
}

// extraFile66 按独立服务选择描述符及核准路径。
func extraFile66(name string) (protoreflect.FileDescriptor, string) {
	return extraFile66Descriptor(name), extraFile66Prefix(name)
}

// extraFile66Descriptor 按服务取生成的描述符，办理人和资料矩阵共用一份。
func extraFile66Descriptor(name string) protoreflect.FileDescriptor {
	// 独立服务各取自身描述符，同前缀不合并文件。
	files := map[string]protoreflect.FileDescriptor{
		"PersonnelExit":       admin.File_admin_service_v1_i_personnel_exit_proto,
		"PersonnelRecords":    admin.File_admin_service_v1_i_personnel_records_proto,
		"PersonnelMove":       admin.File_admin_service_v1_i_personnel_move_proto,
		"PersonnelAssignment": admin.File_admin_service_v1_i_personnel_assignment_proto,
		"PersonnelRelation":   admin.File_admin_service_v1_i_personnel_relation_proto,
		// 原有独立入口使用各自的固定前缀。
		"PersonnelLegacy":  admin.File_admin_service_v1_i_personnel_legacy_proto,
		"PersonnelOpening": admin.File_admin_service_v1_i_personnel_opening_proto,
		"PersonnelEntry":   admin.File_admin_service_v1_i_personnel_entry_proto,
		"PersonnelReissue": admin.File_admin_service_v1_i_personnel_reissue_proto,
	}
	if f := files[name]; f != nil {
		return f
	}
	// 办理人和资料矩阵沿用同一描述符。
	return admin.File_admin_service_v1_i_personnel_fields_proto
}

// extraFile66Prefix 独立入口各有固定前缀，同前缀服务共用核准路径。
func extraFile66Prefix(name string) string {
	const moves = "/admin/v1/enterprise-personnel/"
	// 每个服务只认自身核准前缀，不能命中共用默认前缀。
	paths := map[string]string{
		"PersonnelExit":    perRoutesPrefix,
		"PersonnelRecords": "/admin/v1/enterprise-personnel-records/",
		// 调动、兼任和关系共用企业人员前缀。
		"PersonnelMove":       moves,
		"PersonnelAssignment": moves,
		"PersonnelRelation":   moves,
		// 其余独立入口各自核对固定前缀。
		"PersonnelLegacy":  "/admin/v1/enterprise-personnel-legacy/",
		"PersonnelOpening": "/admin/v1/enterprise-personnel-opening/",
		"PersonnelEntry":   "/admin/v1/enterprise-personnel-entry/",
		"PersonnelReissue": "/admin/v1/enterprise-personnel-reissue/",
	}
	if p := paths[name]; p != "" {
		return p
	}
	// 办理人和资料矩阵沿用同一前缀。
	return "/admin/v1/enterprise-personnel-fields/"
}

// added66 每个描述符必须有对应的动作，附加绑定也不能绕开实际路由核验。
func added66(t *testing.T, name string, actions map[string]string) []perRouteRow {
	t.Helper()
	file, prefix := extraFile66(name)
	svc := file.Services().ByName(protoreflect.Name(name))
	if svc == nil || svc.Methods().Len() != len(actions) {
		t.Fatalf("%s 动作数量变化", name)
	}
	// 每个实际绑定需独立命中固定动作清单。
	var rows []perRouteRow
	for i := range svc.Methods().Len() {
		r := perRouteMethod(t, svc.Methods().Get(i))
		if r.method != "POST" || !strings.HasPrefix(r.path, prefix) || actions[strings.TrimPrefix(r.path, prefix)] != r.rpc {
			t.Fatalf("%s 动作不符 %s", name, r.rpc)
		}
		rows = append(rows, r)
	}
	return rows
}

// TestPER0066Bindings 逐一检查增量服务的方法、路径、入参、返回及生成客户端服务名。
func TestPER0066Bindings(t *testing.T) {
	root := perRoutesRoot(t)
	for name, actions := range actions66() {
		t.Run(name, func(t *testing.T) {
			want := added66(t, name, actions)
			perRouteDiff(t, "OpenAPI", want, perServiceOpenAPI(t, root, name, perRoutesIndex(want)))
			perRouteDiff(t, "前端客户端", want, perServiceClient(t, root, name))
		})
	}
}

// TestPER0066Modes 选账服务逐口要求真实会话。目录与无选账整合服务登录后仍不可达。
func TestPER0066Modes(t *testing.T) {
	extra := allAdded66(t)
	modes := []perInventoryMode{{"目录", directoryFixture, 404}, {"整合", workspaceFixture, 404}, {"选账", bookFixture, 401}}
	for _, mode := range modes {
		t.Run(mode.name, func(t *testing.T) {
			f := mode.newFixture(t)
			// 无人员入口的模式先登录通用目录，证明有效会话也不能进入。
			if mode.want == 404 {
				perInventoryDirectory(t, f, mode.name)
			}
			checkRegistered66(t, f, extra, mode.want == 401)
			client := acceptanceLoopback(t, f.http, f.token)
			for _, r := range extra {
				checkSession66(t, client, r, mode.want)
			}
		})
	}
}

// allAdded66 独立检查清单入口和动作总数，不能以重复路径代替缺项。
func allAdded66(t *testing.T) []perRouteRow {
	t.Helper()
	var extra []perRouteRow
	for name, actions := range actions66() {
		extra = append(extra, added66(t, name, actions)...)
	}
	if len(extra) != 25 || len(perRoutesIndex(extra)) != 25 {
		t.Fatal("增量清单不完整或路径重复")
	}
	return extra
}

// checkRegistered66 枚举实际装配结果，任何额外路径、重复方法和错误的开关状态都报错。
func checkRegistered66(t *testing.T, f *fixture, extra []perRouteRow, enabled bool) {
	t.Helper()
	want := map[string]perRouteRow{}
	if enabled {
		want = perRoutesIndex(append(perInventoryRows(t), extra...))
	}
	ensure(t, f.http.(*khttp.Server).WalkRoute(func(r khttp.RouteInfo) error {
		if !strings.HasPrefix(r.Path, "/admin/v1/enterprise-personnel") {
			return nil
		}
		// 每个路径仅允许命中一次，验证后从待核集合移除。
		if v, ok := want[r.Path]; !ok || v.method != r.Method {
			t.Errorf("额外或错误绑定 %s %s", r.Method, r.Path)
		}
		delete(want, r.Path)
		return nil
	}))
	if len(want) != 0 {
		t.Fatalf("实际服务缺 %d 个入口", len(want))
	}
}

// checkSession66 只认可会话拒绝，不能把参数报错或异常当成鉴权通过。
func checkSession66(t *testing.T, client acceptanceClient, row perRouteRow, want int) {
	t.Helper()
	probe := acceptanceProbe{method: row.method, path: row.path, body: "{}"}
	// 本人入口先解析分页或原单号，使用合法最小请求才能检验会话。
	switch row.rpc {
	case "ListMyEntries":
		probe.body = `{"page":1,"pageSize":1}`
	case "ReadMyEntryStatus":
		probe.body = `{"caseId":"1"}`
	}
	got := client.send(t, probe)
	if got.cache != "no-store" {
		t.Fatalf("%s 响应可缓存", row.rpc)
	}
	// 非选账服务不应注册这些入口，选账服务则必须先验证会话。
	if want == http.StatusNotFound {
		perInventoryUnregistered(t, client, probe, got)
		return
	}
	// 不能把响应状态码以外的解析错误当作登录拒绝。
	acceptanceWant(t, probe, got, acceptanceLoginExpect())
	probe.session = acceptanceForged
	acceptanceWant(t, probe, client.send(t, probe), acceptanceLoginExpect())
}

// TestPER0066Reconnect 每次新建连接只回获准变更时点，撤销后同一令牌也不能读取。
func TestPER0066Reconnect(t *testing.T) {
	l := newFieldLab13(t)
	saved := l.appoint13(t)
	q := form13(t, l.checker, 0)
	preview13(t, l.checker, q)
	save13(t, l.checker, q)
	probe := acceptanceProbe{method: "POST", path: "/admin/v1/" + fieldsPath13 + "notices", body: `{"companyKey":"A"}`, session: acceptanceValid}
	// 两次分别建立连接，不沿用前一次响应或缓存。
	for range 2 {
		out := acceptanceLoopback(t, l.reader.http, l.reader.token).send(t, probe)
		if out.status != 200 || out.cache != "no-store" {
			t.Fatal("重连通知", out.status)
		}
		checkNotice66(t, out.raw)
	}
	l.changeStewards13(t, saved)
	out := acceptanceLoopback(t, l.reader.http, l.reader.token).send(t, probe)
	if out.status != 403 || strings.Contains(out.raw, "changedAt") {
		t.Fatal("撤权后仍可重连读通知", out.status)
	}
}

// checkNotice66 只允许单次修改的一个 UTC 时点，严禁携带矩阵、原因和相关人员信息。
func checkNotice66(t *testing.T, raw string) {
	t.Helper()
	d, ok := strings.CutPrefix(raw, `{"changedAt":["`)
	stamp, end := strings.CutSuffix(d, `"]}`)
	if !ok || !end || !strings.HasSuffix(stamp, "Z") {
		t.Fatal("通知包含非时点内容")
	}
	_, e := time.Parse(time.RFC3339Nano, stamp)
	ensure(t, e)
}
