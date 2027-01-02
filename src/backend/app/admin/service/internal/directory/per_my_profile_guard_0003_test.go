// 本人资料的字段白名单、读取列、查询次数、故障和日志都用测试锁住。
package directory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	entgo "entgo.io/ent"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
)

// selfQuery0003 一次实际执行的查询，只记表和列。
type selfQuery0003 struct {
	table  string   // 表对应的类型名
	fields []string // 指定读取的列，空表示整行
}

// watch 记录之后的每次查询，fail 返回非空时该查询改为故障。
func (w *selfWorld0003) watch(fail func(string) error) *[]selfQuery0003 {
	seen := &[]selfQuery0003{}
	w.db.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			x := entgo.QueryFromContext(ctx)
			*seen = append(*seen, selfQuery0003{table: x.Type, fields: slices.Clone(x.Fields)})
			if err := fail(x.Type); err != nil {
				return nil, err
			}
			return next.Query(ctx, q)
		})
	}))
	return seen
}

// selfSession0003 登录身份核对用到的表由会话包负责，不算资料读取。
var selfSession0003 = []string{"Tenant", "User", "UserCredential", "Membership", "MembershipRole", "Role", "HcmRoleProfile", "HcmAccountEpoch", "HcmPerEntryAccess"}

// selfTables0003 本人资料允许读取的全部表，存放证件号的人员标识表不在其中。
var selfTables0003 = []string{"HcmPersonBinding", "HcmPerPerson", "HcmPerEmployment", "HcmBook", "HcmPerExitCurrent", "HcmPerSegment",
	"HcmPerTerm", "HcmPerStaffUse", "HcmPerStaffOwner", "HcmOrgVersion", "Position"}

// selfSecrets0003 这些表里不允许读取的列。
var selfSecrets0003 = []string{"pay_group", "payor_key", "currency", "note", "person_no", "fte", "quota_key", "occupancy_key",
	"proof_ref", "exit_ref", "subject_key", "planned_until"}

// healthy0003 不注入故障。
func healthy0003(string) error { return nil }

// jsonNames0003 取结构体全部对外字段名，没有标记的字段也算泄露。
func jsonNames0003(v any) []string {
	var out []string
	typ := reflect.TypeOf(v)
	for i := range typ.NumField() {
		out = append(out, strings.Split(typ.Field(i).Tag.Get("json"), ",")[0])
	}
	return out
}

// TestPERSelf0003Whitelist 返回字段与约定逐一相等，多一个或少一个都不通过。
func TestPERSelf0003Whitelist(t *testing.T) {
	require.Equal(t, []string{"linked", "name", "jobs"}, jsonNames0003(MyProfile{}))
	require.Equal(t, []string{"company", "staffNo", "department", "store", "position", "supervisor", "relation", "status", "hiredOn"},
		jsonNames0003(MyProfileJob{}))
	w := newSelfWorld0003(t)
	raw, err := json.Marshal(w.read(w.worker(31, 0)))
	require.NoError(t, err)
	// 夹具里的工资组、发薪主体和备注都带可识别的文字。
	for _, secret := range []string{"敏感", "备注", "CNY", "person31", "job31"} {
		require.NotContains(t, string(raw), secret)
	}
}

// TestPERSelf0003Columns 敏感列和敏感表在查询里就不出现，不能先读出来再丢掉。
func TestPERSelf0003Columns(t *testing.T) {
	w := newSelfWorld0003(t)
	token := w.worker(31, 0)
	w.db.HcmPerSegment.Update().Where(hcmpersegment.EmploymentID(31)).SetSupervisorID(31).ExecX(w.ctx)
	seen := w.watch(healthy0003)
	w.read(token)
	for _, q := range *seen {
		if !slices.Contains(selfSession0003, q.table) {
			checkColumns0003(t, q)
		}
	}
}

// checkColumns0003 离职安排沿用共用读取器取整行，表里没有工资和证件；绑定另有一次只取编号的身份核对。
func checkColumns0003(t *testing.T, q selfQuery0003) {
	t.Helper()
	require.Contains(t, selfTables0003, q.table)
	if q.table != "HcmPerExitCurrent" && q.table != "HcmPersonBinding" {
		require.NotEmpty(t, q.fields, q.table)
	}
	for _, field := range q.fields {
		require.NotContains(t, selfSecrets0003, field, q.table)
	}
}

// TestPERSelf0003QueryCount 一家公司和三家公司的查询次数相同，没有按公司循环查库。
func TestPERSelf0003QueryCount(t *testing.T) {
	w := newSelfWorld0003(t)
	token := w.worker(31, 0)
	seen := w.watch(healthy0003)
	require.Len(t, w.read(token).Jobs, 1)
	one := slices.Clone(*seen)
	w.job(32, 31, 1)
	w.job(33, 31, 2)
	*seen = nil
	require.Len(t, w.read(token).Jobs, 3)
	require.Equal(t, one, *seen)
}

// touched0003 实际查过的表，去掉重复。
func touched0003(seen []selfQuery0003) []string {
	tables := map[string]bool{}
	for _, q := range seen {
		tables[q.table] = true
	}
	return slices.Collect(maps.Keys(tables))
}

// TestPERSelf0003Fault 逐次让每一条查询失败，都必须报错，不能说成没有关联，也不能给出半份资料。
func TestPERSelf0003Fault(t *testing.T) {
	w := newSelfWorld0003(t)
	token, broken, fault := w.worker(31, 0), 0, errors.New("合成数据库故障")
	var seen *[]selfQuery0003
	seen = w.watch(func(string) error {
		if len(*seen) == broken {
			return fault
		}
		return nil
	})
	w.read(token)
	plan := slices.Clone(*seen)
	// 资料用到的每张表都要实际查过，避免夹具变化后漏测。
	require.Subset(t, touched0003(plan), selfTables0003)
	// 同一张表会查多次，按次序注入才能覆盖后面的那几次。
	for n, q := range plan {
		*seen, broken = nil, n+1
		got, err := ReadMyProfile(w.ctx, w.auth, token)
		checkFault0003(t, got, err, q.table)
	}
}

// checkFault0003 出错时不带出已读到的姓名或工作，也不能说成无权限或未登录。
func checkFault0003(t *testing.T, got MyProfile, err error, table string) {
	t.Helper()
	require.Error(t, err, table)
	require.Equal(t, MyProfile{}, got, table)
	require.NotErrorIs(t, err, roles.ErrForbidden, table)
	require.NotErrorIs(t, err, identity.ErrUnauthenticated, table)
}

// TestPERSelf0003ConflictLog 归并冲突只在后台记企业和绑定编号，正常读取不写任何资料。
func TestPERSelf0003ConflictLog(t *testing.T) {
	w := newSelfWorld0003(t)
	token := w.worker(31, 0)
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	w.read(token)
	require.Empty(t, buf.String())
	w.db.HcmPerPerson.UpdateOneID(31).SetState("MERGED").ExecX(w.ctx)
	require.False(t, w.read(token).Linked)
	require.Contains(t, buf.String(), "PER_PROFILE_LINK_CONFLICT tenant=1 binding=")
	for _, private := range []string{"合成员工", "NO31", "person31", "self31"} {
		require.NotContains(t, buf.String(), private)
	}
}
