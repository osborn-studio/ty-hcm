// 空库首位员工由两名独立经办人核准启用，不预建工作、批准件和期间轴。
package server_test

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperidentifier"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/perfile"
)

// openingPath60 固定正式启用入口。
const openingPath60 = "enterprise-personnel-opening/"

// openingCatalog60 两项资格均含本店工资核对，不能借入职审批权办启用。
func openingCatalog60(items []object) []object {
	for _, action := range []string{"enroll_submit", "enroll_check"} {
		fields := object{"file": []string{"write"}, "salary": []string{"read"}}
		p := object{"fields": fields, "states": []string{"STATELESS"}}
		items = append(items, object{"id": "per." + action, "resource": "personnel", "name": action, "action": action, "objects": items[0]["objects"], "profile": p})
	}
	return items
}

// openingFile60 正式模板按核准列逐一填写，样本保留公司原号和真实入职日期。
func openingFile60(t *testing.T, x *formal0037) string {
	t.Helper()
	raw, err := perfile.OpeningLayout.Template(nil)
	require.NoError(t, err)
	sheet, err := perfile.ReadWorkbook(raw)
	require.NoError(t, err)
	// 先核准实际工作表，再准备本次上传。
	x.publish0037(t, "TEMPLATE", "HISTORY", object{"columns": sheet[0].Rows[0], "checkVersion": 1, "signature": strings.Repeat("a", 64)})
	x.publish0037(t, "APPROVAL", "ENABLE", object{"employerKey": "co1", "enabledFrom": x.day})
	row := []string{"合成上级", "13800000001", "其他", "00ZK007", "0008", "co1", "4001", "4001", "post1", "全职", "pay2", "6800.00", "合成银行", "000000000001", "2020-01-02", "正式", "", "是", "是", ""}
	sheet[0].Rows = append(sheet[0].Rows, row)
	raw, err = perfile.Workbook(sheet)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(raw)
}

// openFirst60 复用正式配置，在确认前没有任何雇佣，核对成功后同号回查原工作。
func openFirst60(t *testing.T, x *formal0037) *ent.HcmPerEmployment {
	t.Helper()
	// 公司侧与独立核对角色均按正式入口授权。
	openingGrant60(t, x)
	q := object{"objectId": "a", "templateKey": "rule-HISTORY", "requestId": rand.Text(), "content": openingFile60(t, x)}
	first := x.reader.call(t, openingPath60+"preview", q, 200)
	require.Equal(t, "ELIGIBLE", first["state"])
	q["snapshot"] = first["snapshot"]
	sent := x.reader.call(t, openingPath60+"submit", q, 200)
	require.Equal(t, "PENDING", sent["state"])
	require.Zero(t, x.db.Client.HcmPerEmployment.Query().CountX(x.ctx))
	// 本人、同人异号和独立核对人均按正式复核规则处理。
	answer := openingReview60(t, x, sent, q)
	require.Equal(t, sent, answer)
	return x.db.Client.HcmPerEmployment.Query().OnlyX(x.ctx)
}

// openingGrant60 为本次正式配置授予启用提交和独立核对动作。
func openingGrant60(t *testing.T, x *formal0037) {
	t.Helper()
	o := &originals21{approvalEnv: x.approvalEnv, store: x.store}
	x.store.Uses = data.UseGuard{Clock: o, Scopes: o.scopes}
	perDirect(t, x.fixture, x.maker.User.UserID, "enroll_submit")
	perDirect(t, x.fixture, x.checkerHR.User.UserID, "enroll_check")
	perDirect(t, x.fixture, x.maker.User.UserID, "enroll_check")
}

// openingReview60 校验本人回避、同人异号回避、重复确认只建档一次及重放回执。
func openingReview60(t *testing.T, x *formal0037, sent, q object) object {
	t.Helper()
	// 本人不能自核，同一个独立核对决定不得重复建档。
	check := object{"objectId": "a", "requestId": rand.Text(), "groupId": sent["groupId"], "decision": "PASS", "snapshot": sent["snapshot"]}
	x.reader.call(t, openingPath60+"review", check, 403)
	x.assertOpeningActor60(t, check)
	require.Equal(t, "APPLIED", x.checker.call(t, openingPath60+"review", check, 200)["state"])
	require.Equal(t, "APPLIED", x.checker.call(t, openingPath60+"review", check, 200)["state"])
	return x.reader.call(t, openingPath60+"submit", q, 200)
}

// assertOpeningActor60 同一自然人换账号仍须回避，核对命令使用实际账号、成员和实名绑定。
func (x *formal0037) assertOpeningActor60(t *testing.T, check object) {
	t.Helper()
	alias := authorityAccount(t, x.approvalEnv, "opening_same_person", "enroll_check")
	alias.call(t, openingPath60+"review", check, 403)
	review := x.db.Client.HcmPerReview.Query().OnlyX(x.ctx)
	command := x.db.Client.HcmCommand.GetX(x.ctx, review.CommandID)
	require.Equal(t, fmt.Sprintf("u:%d:m:%d:b:%d", x.maker.User.UserID, review.MemberID, review.BindingID), command.ActorKey)
}

// TestPER0060FirstEmployee 在职起日取启用日，工号照原样使用，首版待遇和关系由正式流程写入。
func TestPER0060FirstEmployee(t *testing.T) {
	x := startFormal0037(t)
	job := openFirst60(t, x)
	db, ctx := x.db.Client, x.ctx
	require.NotNil(t, job.HiredOn)
	require.Equal(t, "2020-01-02", job.HiredOn.Format(time.DateOnly))
	require.Equal(t, "FULL_TIME", job.RelationKind)
	seg := db.HcmPerSegment.Query().OnlyX(ctx)
	require.Equal(t, job.ID, seg.EmploymentID)
	require.Equal(t, "PRIMARY", seg.Kind)
	require.Equal(t, x.day, seg.ValidFrom.Format(time.DateOnly))
	require.Equal(t, "USED", db.HcmPerSeat.Query().OnlyX(ctx).State)
	assertFirstIdentifiers60(t, x, job.PersonID)
	// 正式资料及指令必须能在同库回读。
	require.Equal(t, "APPLIED", db.HcmExecution.Query().OnlyX(ctx).State)
	require.Equal(t, 4, db.HcmPerProfile.Query().CountX(ctx))
	require.Equal(t, job.ID, db.HcmPerPay.Query().OnlyX(ctx).EmploymentID)
	axes := db.HcmPerTerm.Query().Where(hcmperterm.EmploymentID(job.ID)).Select(hcmperterm.FieldAxis).StringsX(ctx)
	require.ElementsMatch(t, []string{"STATUS", "RELATION", "PAY_BASIS"}, axes)
	require.Zero(t, db.HcmPerArrival.Query().CountX(ctx))
}

// assertFirstIdentifiers60 工号和独立核准的证件标记各有一条且均属于首人。
func assertFirstIdentifiers60(t *testing.T, x *formal0037, person int64) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	require.Equal(t, 2, db.HcmPerIdentifier.Query().CountX(ctx))
	staff := db.HcmPerIdentifier.Query().Where(hcmperidentifier.Kind("STAFF")).OnlyX(ctx)
	require.Equal(t, "0008", staff.ValueKey)
	require.Equal(t, person, staff.PersonID)
	// 归属必须来自本次独立核准，原件不代替归属。
	verified := db.HcmPerIdentifier.Query().Where(hcmperidentifier.Kind("VERIFIED")).OnlyX(ctx)
	require.Equal(t, person, verified.PersonID)
	require.Equal(t, "OTHER", verified.Namespace)
	require.Equal(t, "opening", verified.SourceKey)
	require.Equal(t, markerRef60(t, x), verified.ValueKey)
	require.Equal(t, staff.RevisionID, verified.RevisionID)
}
