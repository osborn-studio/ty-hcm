// 授权清点之后缺核准件的新授权只存申请，第二位管理员核准前对任何人都不生效。
package server_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/allocation"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmtenantguard"
	"go-wind-admin/app/admin/service/internal/grantbasis"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
	"google.golang.org/protobuf/encoding/protojson"
)

// holdCase 两位管理员、一位没有任何授权的员工和一个已启用角色，企业已经完成授权清点。
type holdCase struct {
	allocationCase          // 第一位管理员的会话和角色
	second         *fixture // 第二位管理员的会话
	login          object   // 受让员工本人的登录凭据
	user           uint32   // 受让员工账号
}

// newHoldCase 经开户接口和核对结果准备受让员工，再切换到已清点状态。
func newHoldCase(t *testing.T) *holdCase {
	t.Helper()
	f := approvedProfile(t)
	c := &holdCase{}
	c.roleID = enterpriseMemberRole(t, f)
	c.second = secondManager(t, f)
	in := editorInput(t, f)
	in["personKey"] = "m2"
	data := in["directory"].(object)["data"].(object)
	data["username"] = "hold_worker"
	id := hireLinked(t, f, in)
	c.user = uint32(id.(float64))
	c.fixture = f
	guardDocket14(t, f)
	c.login = object{"username": data["username"], "password": data["password"], "grant_type": "password"}
	return c
}

// worker 每次重新登录。登录时才会按当时的有效授权选定账套，旧会话不能代表本人此刻的权限。
func (c *holdCase) worker(t *testing.T) *fixture {
	t.Helper()
	return directLogin(t, c.fixture, c.login)
}

// holds 读取全部待核申请的受理记录。
func (c *holdCase) holds(t *testing.T) []*ent.HcmCommand {
	t.Helper()
	return c.db.Client.HcmCommand.Query().Where(hcmcommand.ActionCode("GRANT_HOLD")).Order(ent.Asc(hcmcommand.FieldID)).AllX(viewer.NewSystemViewerContext(t.Context()))
}

// grantRows 四张授权表、平台角色投影和来源依据的总行数，任何一项变化都说明授权被写入。
func (c *holdCase) grantRows(t *testing.T) [6]int {
	t.Helper()
	ctx, db := viewer.NewSystemViewerContext(t.Context()), c.db.Client
	return [6]int{db.HcmAssignment.Query().CountX(ctx), db.HcmMemberScope.Query().CountX(ctx), db.HcmDirectGrant.Query().CountX(ctx),
		db.HcmDelegation.Query().CountX(ctx), db.MembershipRole.Query().CountX(ctx), db.HcmPerGrantBasis.Query().CountX(ctx)}
}

// guard 读取企业授权版本。
func (c *holdCase) guard(t *testing.T) int64 {
	t.Helper()
	return c.db.Client.HcmTenantGuard.Query().Order(ent.Asc(hcmtenantguard.FieldID)).FirstX(viewer.NewSystemViewerContext(t.Context())).Version
}

// request 角色上限只有六小时，申请期限取其中一小时。
func (c *holdCase) request(t *testing.T, store string) object {
	t.Helper()
	in := c.input(t, c.user, choice("view", store))
	in["until"] = time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	return in
}

// store 使用与页面相同的授权服务，核准接口尚未生成时直接调用。
func (c *holdCase) store() *allocation.Store {
	return allocation.New(c.db.Client, roles.New(c.db.Client))
}

// first 是发起申请的管理员。
func (c *holdCase) first(t *testing.T) roles.Actor {
	t.Helper()
	return sourceActor(t, c.fixture, uint32(c.call(t, "me", nil, 200)["id"].(float64)))
}

// approver 是另一位自然人名下的第二位管理员。
func (c *holdCase) approver(t *testing.T) roles.Actor {
	t.Helper()
	return sourceActor(t, c.fixture, uint32(c.second.call(t, "me", nil, 200)["id"].(float64)))
}

// decision 核准只带申请号、受让人和独立依据。
func (c *holdCase) decision(id int64) allocation.HoldDecision {
	return allocation.HoldDecision{ID: id, User: c.user, Evidence: grantbasis.Evidence{Proof: "review-5", Independent: true}}
}

// latest 返回刚存下的申请号。
func (c *holdCase) latest(t *testing.T) int64 {
	t.Helper()
	rows := c.holds(t)
	require.NotEmpty(t, rows)
	return rows[len(rows)-1].ID
}

// holdRole 经页面接口提交角色范围申请并返回申请号。
func (c *holdCase) holdRole(t *testing.T, in object) int64 {
	t.Helper()
	require.Equal(t, "GRANT_HELD", c.call(t, allocationChange, c.review(t, in), 409)["reason"])
	return c.latest(t)
}

// holdDirect 经页面接口提交个人授权申请并返回申请号。
func (c *holdCase) holdDirect(t *testing.T, q object) int64 {
	t.Helper()
	c.call(t, accessRoot+"preview", q, 200)
	require.Equal(t, "GRANT_HELD", c.call(t, accessRoot+"apply", q, 409)["reason"])
	return c.latest(t)
}

// TestPERGrantHoldRole 清点后没有核准件的角色范围存为待核，不再丢弃经办人的申请，也不写授权。
func TestPERGrantHoldRole(t *testing.T) {
	c := newHoldCase(t)
	before, guard := c.grantRows(t), c.guard(t)
	in := c.request(t, "a")
	p := c.call(t, allocationPreview, in, 200)
	assert.Contains(t, fmt.Sprint(p["after"]), "待核", "预览须说明确认后仍不生效")
	cmd := object{"roleId": in["roleId"], "userId": in["userId"], "action": in["action"], "requestKey": in["requestKey"], "ticket": p["ticket"]}
	out := c.call(t, allocationChange, cmd, 409)
	require.Equal(t, "GRANT_HELD", out["reason"])
	rows := c.holds(t)
	require.Len(t, rows, 1)
	require.Equal(t, "ACCEPTED", rows[0].Outcome)
	require.Equal(t, before, c.grantRows(t))
	require.Equal(t, guard+1, c.guard(t))
	// 同一请求重试只回到原申请。
	c.call(t, allocationChange, cmd, 409)
	require.Len(t, c.holds(t), 1)
	require.Equal(t, guard+1, c.guard(t))
}

// TestPERGrantHoldDirect 清点后没有核准件的个人授权同样只存申请。
func TestPERGrantHoldDirect(t *testing.T) {
	c := newHoldCase(t)
	before, guard := c.grantRows(t), c.guard(t)
	q := directRequest(t, c.fixture, c.user, "GRANT")
	require.Equal(t, true, c.call(t, accessRoot+"preview", q, 200)["pending"], "预览须说明确认后仍不生效")
	out := c.call(t, accessRoot+"apply", q, 409)
	require.Equal(t, "GRANT_HELD", out["reason"])
	require.Len(t, c.holds(t), 1)
	require.Equal(t, before, c.grantRows(t))
	require.Equal(t, guard+1, c.guard(t))
	// 同一请求重试只回到原申请。
	c.call(t, accessRoot+"apply", q, 409)
	require.Len(t, c.holds(t), 1)
}

// scopeApproval 为一次角色范围申请生成受控核准件，内容须与提交的申请完全一致。
func scopeApproval(t *testing.T, f *fixture, q object) object {
	t.Helper()
	raw, err := json.Marshal(q)
	require.NoError(t, err)
	in := &api.AllocationInput{}
	require.NoError(t, protojson.Unmarshal(raw, in))
	out := grantApproval(t, f, "m2", in)
	out["kind"] = grantbasis.Assignment
	return out
}
