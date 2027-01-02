// 报到、亲验和仅有消息必须经正式入口受理：可重放、可回读、失败整笔回滚。
package server_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmdirectgrant"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperarrival"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperfollowup"
	"go-wind-admin/pkg/entgo/viewer"
)

// arrivalPath42 是三类到岗事实的正式管理端入口前缀。
const arrivalPath42 = "enterprise-personnel-arrival/"

// TestPER0042ArrivalEntries 仅有消息只记来源待核，报到与亲验各自独立受理并可回读。
func TestPER0042ArrivalEntries(t *testing.T) {
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.enableArrival42(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	// 先收消息：只留来源待核，不产生实到、人员或号额。
	a.checkMessage42(t, a.arrival42(t, "message", a.messageBody42(day, "77"), 200), day)
	// 实到与消息、亲验各自独立受理，当日跟进同事务登记。
	report := a.report42(t, day, "31")
	a.checkReported42(t, report, day)
	// 亲验只追加本人与证件原件的现场核对，结论仍由确认步骤写入。
	a.inspect42(t, report["arrivalId"].(string), 200)
	a.checkInspected42(t, day)
}

// TestPER0042ArrivalReplay 同请求号只受理一次，回读与重放不新增事实或跟进。
func TestPER0042ArrivalReplay(t *testing.T) {
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.enableArrival42(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	q := a.messageBody42(day, "71")
	first := a.arrival42(t, "message", q, 200)
	require.Equal(t, first["arrivalId"], a.arrival42(t, "message", q, 200)["arrivalId"])
	require.Equal(t, 1, db.HcmPerArrival.Query().Where(hcmperarrival.Kind("MESSAGE")).CountX(ctx))
	// 换请求号再记同样来源是并存的另一条消息事实，不覆盖原消息。
	second := a.arrival42(t, "message", a.messageBody42(day, "72"), 200)
	require.NotEqual(t, first["arrivalId"], second["arrivalId"])
	require.Equal(t, 2, db.HcmPerArrival.Query().Where(hcmperarrival.Kind("MESSAGE")).CountX(ctx))
	r := a.reportBody42(day, "31")
	report := a.arrival42(t, "report", r, 200)
	require.Equal(t, report["arrivalId"], a.arrival42(t, "report", r, 200)["arrivalId"])
	require.Equal(t, 1, db.HcmPerArrival.Query().Where(hcmperarrival.Kind("REPORT")).CountX(ctx))
	require.Equal(t, 1, db.HcmPerFollowup.Query().CountX(ctx))
}

// TestPER0042ArrivalReject 未取得到岗资格、版本过期、重复实到和错误亲验均拒绝。
func TestPER0042ArrivalReject(t *testing.T) {
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	day := a.before.BusinessDate.Format(time.DateOnly)
	// 尚无本店到岗执行权时不得登记。
	a.arrival42(t, "report", a.reportBody42(day, "41"), 403)
	a.enableArrival42(t)
	// 非法日期、缺签署与过期版本均不落事实。
	a.rejectBefore42(t, day)
	report := a.report42(t, day, "43")
	// 已有实到时不能再报第二条；消息来源可并存，但不能当作实到或代替核实。
	a.arrival42(t, "report", a.reportBody42(day, "44"), 409)
	a.arrival42(t, "message", a.messageBody42(day, "45"), 200)
	require.Equal(t, 1, a.db.Client.HcmPerArrival.Query().Where(hcmperarrival.Kind("MESSAGE")).CountX(viewer.NewSystemViewerContext(t.Context())))
	// 亲验只认本修订已保存的实到。
	a.inspect42(t, "999999", 409)
	a.inspect42(t, report["arrivalId"].(string), 200)
	require.Equal(t, 1, a.db.Client.HcmPerArrival.Query().Where(hcmperarrival.Kind("REPORT")).CountX(viewer.NewSystemViewerContext(t.Context())))
}

// TestPER0042ArrivalRace 并发同义的两次报到只有一笔提交，失败方整笔回滚。
func TestPER0042ArrivalRace(t *testing.T) {
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.enableArrival42(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	version := fmt.Sprint(a.currentVersion42(t))
	body := func(source string) object {
		return object{"caseId": fmt.Sprint(a.docket.CaseID), "expectedVersion": version, "actualDay": day, "sourceRef": source, "requestId": rand.Text()}
	}
	require.ElementsMatch(t, []int{200, 409}, a.race42(t, body("51"), body("52")))
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	require.Equal(t, 1, db.HcmPerArrival.Query().Where(hcmperarrival.Kind("REPORT")).CountX(ctx))
	require.Equal(t, 1, db.HcmPerFollowup.Query().CountX(ctx))
}

// TestPER0042ArrivalClosedWindow 已生效的原单不再接受迟到消息或追加亲验。
func TestPER0042ArrivalClosedWindow(t *testing.T) {
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	day := a.before.BusinessDate.Format(time.DateOnly)
	// 原经办接受到岗资格后由本店查验人签署，再完成首次生效。
	perDirect(t, a.fixture, a.account, "execute")
	report := a.arrivalRow42(t, a.officerArrival42(t, "report", a.reportBody42(day, "81")))
	visit := object{"caseId": fmt.Sprint(a.docket.CaseID), "arrivalId": fmt.Sprint(report.ID),
		"expectedVersion": fmt.Sprint(a.currentVersion42(t)), "personSeen": true, "originalSeen": true, "match": true, "requestId": rand.Text()}
	a.officerArrival42(t, "inspect", visit)
	a.applyOnce16(t)
	a.closedWindow42(t, day, report.ID)
}

// closedWindow42 生效后迟到消息与再次亲验均被拒，原事实和当日跟进不增写。
func (a *registeredExecution) closedWindow42(t *testing.T, day string, reportID int64) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	// 生效后到岗窗口关闭，任何迟到消息都不能追加入已建人员的原单。
	code, out := postAs42(t, a.officer, "message", a.messageBody42(day, "82"))
	require.Equal(t, 409, code, out)
	// 再次亲验同样关闭，不得追加到旧报到之后。
	visit := object{"caseId": fmt.Sprint(a.docket.CaseID), "arrivalId": fmt.Sprint(reportID),
		"expectedVersion": fmt.Sprint(a.currentVersion42(t)), "personSeen": true, "originalSeen": true, "match": true, "requestId": rand.Text()}
	code, out = postAs42(t, a.officer, "inspect", visit)
	require.Equal(t, 409, code, out)
	require.Equal(t, 2, db.HcmPerArrival.Query().CountX(ctx))
	require.Equal(t, 1, db.HcmPerFollowup.Query().CountX(ctx))
}

// TestPER0040ArrivalRollback 报到已写入但按日跟进失败时，事实、命令和跟进一并撤销。
func TestPER0040ArrivalRollback(t *testing.T) {
	a := execution0017(t)
	authorizeOnboard(t, a.approvalEnv, a.spec)
	a.enableArrival42(t)
	day := a.before.BusinessDate.Format(time.DateOnly)
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	stop := rejectPERFollowup(db)
	q := a.reportBody42(day, "61")
	a.arrival42(t, "report", q, 503)
	stop()
	// 失败不遗留事实、命令或跟进。
	require.Zero(t, db.HcmPerArrival.Query().CountX(ctx))
	require.Zero(t, db.HcmPerFollowup.Query().CountX(ctx))
	require.False(t, db.HcmCommand.Query().Where(hcmcommand.RequestKey(q["requestId"].(string))).ExistX(ctx))
	// 原请求重试可以完成。
	require.Equal(t, "REPORTED", a.arrival42(t, "report", q, 200)["state"])
}

// checkMessage42 消息只留来源待核，绝不生成实到、人员或号额。
func (a *registeredExecution) checkMessage42(t *testing.T, msg object, day string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	require.Equal(t, "MESSAGE", msg["state"])
	require.Equal(t, "MESSAGE", msg["kind"])
	require.Empty(t, msg["actualDay"])
	require.Equal(t, day, msg["reportedDay"])
	require.Zero(t, db.HcmPerEmployment.Query().CountX(ctx))
	require.Zero(t, db.HcmPerPerson.Query().CountX(ctx))
	require.Zero(t, db.HcmPerStaffOwner.Query().CountX(ctx))
	require.NotZero(t, db.HcmPerArrival.Query().Where(hcmperarrival.CaseID(a.docket.CaseID), hcmperarrival.Kind("MESSAGE")).CountX(ctx))
}

// checkReported42 实到回读只认当前修订最近一次事实，并已登记当日跟进。
func (a *registeredExecution) checkReported42(t *testing.T, report object, day string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	require.Equal(t, "REPORTED", report["state"])
	require.Equal(t, 1, db.HcmPerFollowup.Query().Where(hcmperfollowup.CaseID(a.docket.CaseID), hcmperfollowup.Kind("ATTENDANCE")).CountX(ctx))
	detail := a.detail42(t, 200)
	require.Equal(t, "REPORTED", detail["state"])
	require.Equal(t, day, detail["actualDay"])
	require.Len(t, detail["facts"], 2)
}

// checkInspected42 亲验后回读最新为查验，确认结论仍为空。
func (a *registeredExecution) checkInspected42(t *testing.T, day string) {
	t.Helper()
	detail := a.detail42(t, 200)
	require.Equal(t, "INSPECTED", detail["state"])
	require.Equal(t, day, detail["actualDay"])
	require.Len(t, detail["facts"], 3)
	require.Empty(t, detail["checkState"])
}

// rejectBefore42 非法日期、缺签署与过期版本均不落事实。
func (a *registeredExecution) rejectBefore42(t *testing.T, day string) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	bad := a.reportBody42(day, "41")
	bad["actualDay"] = "2028-02-30"
	a.arrival42(t, "report", bad, 400)
	a.arrival42(t, "inspect", object{"caseId": fmt.Sprint(a.docket.CaseID), "arrivalId": "1", "expectedVersion": "1",
		"personSeen": true, "originalSeen": false, "match": true, "requestId": rand.Text()}, 400)
	stale := a.reportBody42(day, "42")
	stale["expectedVersion"] = "1"
	a.arrival42(t, "report", stale, 409)
	require.Zero(t, db.HcmPerArrival.Query().CountX(ctx))
	require.Zero(t, db.HcmPerFollowup.Query().CountX(ctx))
}

// race42 并发提交两笔报到，忙等按同一请求号重排，返回各自最终状态码。
func (a *registeredExecution) race42(t *testing.T, first, second object) []int {
	t.Helper()
	var wait sync.WaitGroup
	codes := make([]int, 2)
	for i, body := range []object{first, second} {
		wait.Add(1)
		go func(i int, body object) {
			defer wait.Done()
			codes[i] = a.arrivalCode42(t, "report", body)
		}(i, body)
	}
	wait.Wait()
	return codes
}

// arrivalRow42 按回执编号回读原事实，供后续状态断言使用。
func (a *registeredExecution) arrivalRow42(t *testing.T, out object) *ent.HcmPerArrival {
	t.Helper()
	id, err := strconv.ParseInt(fmt.Sprint(out["arrivalId"]), 10, 64)
	require.NoError(t, err)
	return a.db.Client.HcmPerArrival.GetX(viewer.NewSystemViewerContext(t.Context()), id)
}

// enableArrival42 只给原经办加到岗执行权，其余授权不变。
func (a *registeredExecution) enableArrival42(t *testing.T) {
	t.Helper()
	db, ctx := a.db.Client, viewer.NewSystemViewerContext(t.Context())
	maker := db.HcmDirectGrant.Query().Where(hcmdirectgrant.MembershipID(a.docket.OwnerMember), hcmdirectgrant.ItemID("per.entry")).OnlyX(ctx)
	perDirect(t, a.fixture, float64(maker.UserID), "execute")
}

// currentVersion42 读取本次办理稿当前版本，入口不接受页面旧值。
func (a *registeredExecution) currentVersion42(t *testing.T) int64 {
	t.Helper()
	return a.db.Client.HcmPerDocket.GetX(viewer.NewSystemViewerContext(t.Context()), a.docket.ID).Version
}

// dbVersion42 以系统视图读当前办理版本，供请求体使用。
func (a *registeredExecution) dbVersion42() int64 {
	return a.db.Client.HcmPerDocket.GetX(viewer.NewSystemViewerContext(context.Background()), a.docket.ID).Version
}

// reportBody42 按当前办理版本构造报到请求。
func (a *registeredExecution) reportBody42(day, source string) object {
	return object{"caseId": fmt.Sprint(a.docket.CaseID), "expectedVersion": fmt.Sprint(a.dbVersion42()), "actualDay": day,
		"sourceRef": source, "requestId": rand.Text()}
}

// messageBody42 构造仅有消息的请求，只带来源与所指业务日。
func (a *registeredExecution) messageBody42(day, source string) object {
	return object{"caseId": fmt.Sprint(a.docket.CaseID), "expectedVersion": fmt.Sprint(a.dbVersion42()), "sourceRef": source,
		"reportedDay": day, "requestId": rand.Text()}
}

// arrival42 以原经办会话调用正式入口并核对返回码。
func (a *registeredExecution) arrival42(t *testing.T, action string, in object, want int) object {
	t.Helper()
	code, out := a.post42(t, action, in)
	require.Equal(t, want, code, out)
	return out
}

// arrivalCode42 只返回状态码；并发限额退避后重新排队，不把忙等当成结果。
func (a *registeredExecution) arrivalCode42(t *testing.T, action string, in object) int {
	t.Helper()
	for retry := 0; retry < 20; retry++ {
		code, _ := a.post42(t, action, in)
		// 429 才是并发受理限额，沿用同一请求号重试。503 是服务故障，直接交给断言。
		if code != 429 {
			return code
		}
		time.Sleep(50 * time.Millisecond)
	}
	return 429
}

// detail42 回读本原单的到岗事实与查验结论。
func (a *registeredExecution) detail42(t *testing.T, want int) object {
	t.Helper()
	return a.arrival42(t, "detail", object{"caseId": fmt.Sprint(a.docket.CaseID)}, want)
}

// post42 发送真实 HTTP 请求，不经过内部服务直调。
func (a *registeredExecution) post42(t *testing.T, action string, in object) (int, object) {
	t.Helper()
	return postAs42(t, a.reader, action, in)
}

// postAs42 以指定已登录身份发送到岗请求。
func postAs42(t *testing.T, f *fixture, action string, in object) (int, object) {
	t.Helper()
	body, err := json.Marshal(in)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/admin/v1/"+arrivalPath42+action, strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	out := httptest.NewRecorder()
	f.http.ServeHTTP(out, req)
	var reply object
	if out.Body.Len() > 0 {
		_ = json.Unmarshal(out.Body.Bytes(), &reply)
	}
	return out.Code, reply
}

// report42 按当前办理版本登记实到。
func (a *registeredExecution) report42(t *testing.T, day, source string) object {
	t.Helper()
	return a.arrival42(t, "report", a.reportBody42(day, source), 200)
}

// inspect42 按本次实到登记亲验。
func (a *registeredExecution) inspect42(t *testing.T, id string, want int) object {
	t.Helper()
	return a.arrival42(t, "inspect", object{"caseId": fmt.Sprint(a.docket.CaseID), "arrivalId": id,
		"expectedVersion": fmt.Sprint(a.currentVersion42(t)), "personSeen": true, "originalSeen": true, "match": true, "requestId": rand.Text()}, want)
}

// rejectPERFollowup 拒绝按日跟进写入，返回恢复原行为的开关。
func rejectPERFollowup(db *ent.Client) func() {
	broken := true
	db.HcmPerFollowup.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(c context.Context, m ent.Mutation) (ent.Value, error) {
			// 注入期间每次跟进写入都失败，撤销后原请求可原样重试。
			if broken {
				return nil, fmt.Errorf("合成跟进失败")
			}
			return next.Mutate(c, m)
		})
	})
	return func() { broken = false }
}
