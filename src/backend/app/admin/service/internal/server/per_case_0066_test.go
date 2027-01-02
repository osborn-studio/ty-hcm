// 装配核验复用四十个旧契约的核对工具，逐个检查追加动作及三种真实模式。
package server_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"

	khttp "github.com/go-kratos/kratos/v2/transport/http"
	admin "go-wind-admin/api/gen/go/admin/service/v1"
	"go-wind-admin/app/admin/service/internal/server"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// actions66 独立固定已合入的增量服务、动作及唯一路径。
func actions66() map[string]map[string]string {
	out := baseActions66()
	// 选账后的人事准备操作。
	out["PersonnelPageDraft"] = pageDraftActions66()
	out["PersonnelPreparation"] = map[string]string{"drafts/arrange": "ChangeEntryArrangement", "drafts/posts": "ListEntryPosts", "drafts/login": "CheckEntryLogin"}
	// 其余人事增量动作保留原契约。
	out["PersonnelReassignment"] = map[string]string{"approvals/candidates": "ListReassignmentCandidates"}
	out["PersonnelPageCompare"] = map[string]string{"approvals/compare": "ReadPersonnelPageCompare"}
	maps.Copy(out, addedActions66())
	maps.Copy(out, map[string]map[string]string{
		"PersonnelPages":      {"entries/list": "ListPersonnelEntries", "moves/list": "ListPersonnelMoves", "exits/list": "ListPersonnelExits"},
		"PersonnelMove":       {"moves/create": "CreatePersonnelMove", "moves/pay": "ReadPersonnelMovePay"},
		"PersonnelAssignment": {"assignments/create": "CreatePersonnelAssignment", "assignments/end/preview": "PreviewPersonnelAssignmentEnd", "assignments/end": "CreatePersonnelAssignmentEnd"},
		"PersonnelRelation":   {"relations/create": "CreatePersonnelRelation"},
		"PersonnelExit":       {"exits/issue": "IssuePersonnelExit"},
		"NameReview":          {"names/tasks": "ListNameTasks", "names/task": "GetNameTask", "names/original": "ReadNameOriginal", "names/decide": "DecideNameTask"},
		"PersonnelDaily":      {"list": "ListDaily", "detail": "DetailDaily", "reveal": "RevealDaily", "export": "ExportDaily"},
		"PersonnelIntake":     {"template": "TemplateIntake", "begin": "BeginIntake", "part": "PartIntake", "preview": "PreviewIntake", "confirm": "ConfirmIntake"},
	})
	return out
}

// pageDraftActions66 登记全部草稿动作并对照源服务。
func pageDraftActions66() map[string]string {
	return map[string]string{
		"drafts/revision/save": "SavePersonnelPageRevision",
		"drafts/revision/void": "VoidPersonnelPageRevision",
		"drafts/entry/create":  "CreateEntryPageDraft",
		"drafts/entry/save":    "SaveEntryPageDraft",
		"drafts/entry/read":    "ReadEntryPageDraft",
	}
}

// baseActions66 原有的办理人、资料、本人查询和旧开单入口。
func baseActions66() map[string]map[string]string {
	out := map[string]map[string]string{
		"PersonnelStewards": {"stewards/read": "ReadStewards", "stewards/set": "SetStewards"},
		"PersonnelFields":   {"read": "ReadFieldMatrix", "preview": "PreviewFieldMatrix", "save": "SaveFieldMatrix", "history": "FieldHistory", "notices": "FieldNotices"},
		"PersonnelSelf": {"read": "ReadMyEntry", "save": "SaveMyEntry", "declare": "DeclareMyEntry",
			"photo": "UploadMyEntryPhoto", "answer": "AnswerMyEntry"},
		"PersonnelVerify": {"proxy/switch": "SwitchEntryProxy", "proxy/save": "SaveEntryProxy", "proxy/upload": "UploadEntryProxyPhoto", "material/view": "ViewEntryMaterial",
			"material/shown": "AckEntryMaterialView", "item/verify": "VerifyEntryItem", "dispute/resolve": "ResolveEntryDispute",
			"proxy/witness": "WitnessEntryProxy", "read": "ReadEntryVerification", "original/view": "ViewApprovalOriginal", "original/shown": "AckApprovalOriginal"},
	}
	maps.Copy(out, issueActions66())
	return out
}

// issueActions66 本人查询、重开、启用和首次发单的既有入口。
func issueActions66() map[string]map[string]string {
	return map[string]map[string]string{
		"PersonnelProfile": {"basis": "ReadProfileBasis", "phone": "ChangeProfilePhone",
			"card/basis": "ReadCardBasis", "card/submit": "SubmitCard", "card/reviews": "ListCardReviews",
			"card/return": "ReturnCard", "card/confirm": "ConfirmCard", "card/photo": "ReadCardPhoto", "card/display": "DisplayCardPhoto",
			"identity": "ChangeProfileIdentity", "current": "ReadProfileCurrent", "material": "UploadProfileMaterial"},
		"PersonnelEntry":   {"list": "ListMyEntries", "status": "ReadMyEntryStatus"},
		"PersonnelReissue": {"reopen": "ReissueEntry"},
		// 启用模板、待办和核对沿用同一个路径前缀。
		"PersonnelOpeningPage": {"template": "TemplateOpening", "list": "ListOpening", "detail": "DetailOpening"},
		"PersonnelOpening":     {"preview": "PreviewOpening", "submit": "SubmitOpening", "review": "ReviewOpening"},
		"PersonnelLegacy":      {"receipt": "ReadLegacyReceipt"},
		"PersonnelIssue": {"drafts/issue": "IssuePersonnelEntry", "drafts/ownership": "HandleEntryOwnership",
			"old-staff/prepare": "PrepareOldStaff", "old-staff/upload": "UploadOldStaff", "old-staff/tasks": "ListOldStaff",
			"old-staff/view": "ViewOldStaff", "old-staff/shown": "ShowOldStaff", "old-staff/decide": "DecideOldStaff"},
	}
}

// addedActions66 本合并线合入的核对、激活、到岗和交接入口。
func addedActions66() map[string]map[string]string {
	out := map[string]map[string]string{
		"PersonnelRecords": {
			"open": "OpenPersonnelRecordPair", "inspect": "InspectPersonnelRecordPair",
			"identity": "ReadPersonnelRecordIdentity", "review": "ReviewPersonnelRecordPair",
		},
		"PersonnelActivation": {
			"enterprise-personnel-activation/issue": "IssueActivation", "personnel-activation/consume": "ConsumeActivation",
			"enterprise-personnel-activation/result": "ReadActivationResult",
		},
	}
	maps.Copy(out, arrivalFollowupActions66())
	return out
}

// arrivalFollowupActions66 报到查验与交接事项办理的入口。
func arrivalFollowupActions66() map[string]map[string]string {
	return map[string]map[string]string{
		"PersonnelReschedule": {"preview": "PreviewReschedule", "submit": "SubmitReschedule", "read": "ReadReschedule", "expiry": "RecheckRescheduleExpiry"},
		"PersonnelArrival": {
			"notices": "ArrivalNotices", "report": "ReportPersonnelArrival", "inspect": "InspectPersonnelArrival",
			"message": "RecordPersonnelArrivalMessage", "detail": "ReadPersonnelArrival",
			"objection": "RecordPersonnelArrivalObjection", "verify": "VerifyPersonnelArrival",
		},
		"PersonnelFollowup": {
			"detail": "ReadPersonnelFollowups", "reassign": "ReassignPersonnelFollowup", "close": "ClosePersonnelFollowup", "correct": "CorrectPersonnelFollowup",
			"note": "AddPersonnelFollowupNote", "manual": "ManualCheckPersonnelFollowup", "result": "RecordPersonnelFollowupDelivery",
		},
	}
}

// extraService66 一项增量服务的描述符和路径前缀。
type extraService66 struct {
	file   protoreflect.FileDescriptor // 管理端服务描述符
	prefix string                      // 固定路径前缀
}

// extraServices66 各增量服务的描述符和前缀，未列服务沿用资料矩阵。
var extraServices66 = map[string]extraService66{
	"PersonnelPages":        {admin.File_admin_service_v1_i_personnel_pages_proto, perRoutesPrefix},
	"PersonnelPageDraft":    {admin.File_admin_service_v1_i_personnel_page_draft_proto, "/admin/v1/enterprise-personnel/"},
	"PersonnelPreparation":  {admin.File_admin_service_v1_i_personnel_preparation_proto, "/admin/v1/enterprise-personnel/"},
	"PersonnelReassignment": {admin.File_admin_service_v1_i_personnel_candidates_proto, perRoutesPrefix},
	"PersonnelPageCompare":  {admin.File_admin_service_v1_i_personnel_page_compare_proto, perRoutesPrefix},
	"PersonnelMove":         {admin.File_admin_service_v1_i_personnel_move_proto, perRoutesPrefix},
	"PersonnelAssignment":   {admin.File_admin_service_v1_i_personnel_assignment_proto, perRoutesPrefix},
	"PersonnelRelation":     {admin.File_admin_service_v1_i_personnel_relation_proto, perRoutesPrefix},
	"PersonnelExit":         {admin.File_admin_service_v1_i_personnel_exit_proto, perRoutesPrefix},

	"PersonnelReschedule":  {admin.File_admin_service_v1_i_personnel_reschedule_proto, "/admin/v1/enterprise-personnel-reschedule/"},
	"PersonnelProfile":     {admin.File_admin_service_v1_i_personnel_profile_proto, "/admin/v1/enterprise-personnel-profile/"},
	"NameReview":           {admin.File_admin_service_v1_i_name_review_proto, "/admin/v1/enterprise-personnel/"},
	"PersonnelDaily":       {admin.File_admin_service_v1_i_personnel_daily_proto, "/admin/v1/enterprise-personnel-daily/"},
	"PersonnelIntake":      {admin.File_admin_service_v1_i_personnel_intake_proto, "/admin/v1/enterprise-personnel-intake/"},
	"PersonnelVerify":      {admin.File_admin_service_v1_i_personnel_verify_proto, "/admin/v1/enterprise-personnel-verify/"},
	"PersonnelSelf":        {admin.File_admin_service_v1_i_personnel_self_proto, "/admin/v1/my-entry/"},
	"PersonnelLegacy":      {admin.File_admin_service_v1_i_personnel_legacy_proto, "/admin/v1/enterprise-personnel-legacy/"},
	"PersonnelOpeningPage": {admin.File_admin_service_v1_i_personnel_opening_page_proto, "/admin/v1/enterprise-personnel-opening/"},
	"PersonnelOpening":     {admin.File_admin_service_v1_i_personnel_opening_proto, "/admin/v1/enterprise-personnel-opening/"},
	"PersonnelEntry":       {admin.File_admin_service_v1_i_personnel_entry_proto, "/admin/v1/enterprise-personnel-entry/"},
	"PersonnelReissue":     {admin.File_admin_service_v1_i_personnel_reissue_proto, "/admin/v1/enterprise-personnel-reissue/"},
	"PersonnelIssue":       {admin.File_admin_service_v1_i_personnel_issue_proto, "/admin/v1/enterprise-personnel/"},
	"PersonnelRecords":     {admin.File_admin_service_v1_i_personnel_records_proto, "/admin/v1/enterprise-personnel-records/"},
	// 激活含独立的公开设密入口，统一按管理端前缀逐方法核对。
	"PersonnelActivation": {admin.File_admin_service_v1_i_personnel_activation_proto, "/admin/v1/"},
	"PersonnelArrival":    {admin.File_admin_service_v1_i_personnel_arrival_proto, "/admin/v1/enterprise-personnel-arrival/"},
	"PersonnelFollowup":   {admin.File_admin_service_v1_i_personnel_followup_proto, "/admin/v1/enterprise-personnel-followup/"},
}

// extraFile66 按独立服务选择描述符及核准路径。
func extraFile66(name string) (protoreflect.FileDescriptor, string) {
	if row, ok := extraServices66[name]; ok {
		return row.file, row.prefix
	}
	// 办理人和资料矩阵沿用同一描述符。
	return admin.File_admin_service_v1_i_personnel_fields_proto, "/admin/v1/enterprise-personnel-fields/"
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
			// 本人入口先核对材料依赖，使用同一选账平台和合成登记装配全部入口。
			if mode.want == http.StatusUnauthorized {
				f.http = server.NewPersonnelHTTP(f.platform, f.db.Client, keysFormal0037(t, "ASSET"))
			}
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
	if len(extra) != 111 || len(perRoutesIndex(extra)) != 111 {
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
		// 人员前缀之外的公开激活设密入口也只按增量清单核对。
		if !strings.HasPrefix(r.Path, "/admin/v1/enterprise-personnel") && !strings.HasPrefix(r.Path, "/admin/v1/my-entry/") {
			if _, ok := want[r.Path]; !ok {
				return nil
			}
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
	probe := sessionProbe66(t, row)
	got := client.send(t, probe)
	if got.cache != "no-store" {
		t.Fatalf("%s 响应可缓存", row.rpc)
	}
	// 非选账服务不应注册这些入口，选账服务则必须先验证会话。
	if want == http.StatusNotFound {
		perInventoryUnregistered(t, client, probe, got)
		return
	}
	// 公开激活设密入口不靠会话鉴权，由独立断言核对参数拒绝。
	if row.rpc == "ConsumeActivation" {
		checkConsumeSession66(t, client, probe, got)
		return
	}
	// 不能把响应状态码以外的解析错误当作登录拒绝。
	acceptanceWant(t, probe, got, acceptanceLoginExpect())
	probe.session = acceptanceForged
	acceptanceWant(t, probe, client.send(t, probe), acceptanceLoginExpect())
}

// sessionProbe66 为需要先过参数的入口准备规范正文。
func sessionProbe66(t *testing.T, row perRouteRow) acceptanceProbe {
	probe := acceptanceProbe{method: row.method, path: row.path, body: "{}"}
	// 本人入口和激活入口先核参数，合法请求才能真实核验会话。
	switch row.rpc {
	case "ListMyEntries":
		probe.body = `{"page":1,"pageSize":1}`
	case "ReadMyEntryStatus", "ReadMyEntry":
		probe.body = `{"caseId":"1"}`
	case "SaveMyEntry", "DeclareMyEntry", "UploadMyEntryPhoto", "AnswerMyEntry":
		probe.body = selfProbe66(t, row.rpc)
	case "IssueActivation":
		probe.body = `{"userId":1,"requestId":"1"}`
	case "ReadActivationResult":
		probe.body = `{"userId":1}`
	}
	return probe
}

// checkConsumeSession66 公开设密入口不要求会话，空参数只能由参数校验拒绝。
func checkConsumeSession66(t *testing.T, client acceptanceClient, probe acceptanceProbe, got acceptanceReply) {
	t.Helper()
	acceptanceWant(t, probe, got, acceptanceInvalid(acceptanceEmpty))
	probe.session = acceptanceForged
	acceptanceWant(t, probe, client.send(t, probe), acceptanceInvalid(acceptanceEmpty))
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

// selfProbe66 用最小合法参数核实请求必须先取得本人会话。
func selfProbe66(t *testing.T, rpc string) string {
	t.Helper()
	q := object{"caseId": "1", "revision": "1", "version": "1", "epoch": "1", "requestId": "self-probe"}
	switch rpc {
	case "SaveMyEntry":
		q["mask"], q["values"] = []string{"name"}, object{"name": "合成姓名"}
	case "DeclareMyEntry":
		q["truth"] = true
	case "UploadMyEntryPhoto":
		q["phase"], q["category"], q["extension"] = "BEGIN", "ID_BOTH", "png"
		q["sequence"], q["edition"], q["size"], q["digest"] = 1, "1", "1", strings.Repeat("a", 64)
	case "AnswerMyEntry":
		q["action"] = "CONFIRM"
	}
	// 全部通过管理端相同的 JSON 字段编码。
	raw, err := json.Marshal(q)
	ensure(t, err)
	return string(raw)
}
