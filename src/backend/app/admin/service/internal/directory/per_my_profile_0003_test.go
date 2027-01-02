// 本人资料只来自当前登录会话：换人、换公司、归并、离职和撤权都要落到同一份结果里。
package directory

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tx7do/go-utils/password"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmpersegment"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperterm"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/roles"
)

// exit 给一份工作登记最后工作日，已批准但未到日期的安排不应让员工看到。
func (w *selfWorld0003) exit(job, book int64, last time.Time) {
	w.db.HcmPerExitCurrent.Create().SetTenantID(1).SetBookID(book).SetEmploymentID(job).SetRevisionID(7).SetApprovalID(8).
		SetSubmitBindingID(9).SetLastDay(last).SetState("CONFIRMED").ExecX(w.ctx)
}

// dedicate 把账号改成入职专用，必须在登录之前调用。
func (w *selfWorld0003) dedicate(user, binding int64) *ent.HcmPerEntryAccess {
	return w.db.HcmPerEntryAccess.Create().SetTenantID(1).SetBookID(8).SetCaseID(31).SetUserID(user).SetRegistrationID(31).
		SetMemberID(user).SetEpoch(1).SetBindingID(binding).SetDedicated(true).SetState("WRITABLE").SaveX(w.ctx)
}

// waiting 待入职的专用账号读不到任何资料，菜单判断也回答否。
func (w *selfWorld0003) waiting(token string) {
	w.t.Helper()
	got, err := ReadMyProfile(w.ctx, w.auth, token)
	require.ErrorIs(w.t, err, roles.ErrForbidden)
	require.Equal(w.t, MyProfile{}, got)
	ready, err := DedicatedProfile(w.ctx, w.auth, token)
	require.NoError(w.t, err)
	require.False(w.t, ready)
}

// TestPERSelf0003OwnOnly 两名员工分别登录，各自只能看到自己的姓名和工号。
func TestPERSelf0003OwnOnly(t *testing.T) {
	w := newSelfWorld0003(t)
	one, two := w.worker(31, 0), w.worker(32, 0)
	a, b := w.read(one), w.read(two)
	want := MyProfileJob{Company: "合成公司0", StaffNo: "NO31", Department: "合成部门", Store: "合成门店", Position: "接待",
		Relation: "全职", Status: "正式", HiredOn: w.day.AddDate(-1, 0, 31).Format(time.DateOnly)}
	require.Equal(t, MyProfile{Linked: true, Name: "合成员工31", Jobs: []MyProfileJob{want}}, a)
	require.Equal(t, "合成员工32", b.Name)
	require.Len(t, b.Jobs, 1)
	require.Equal(t, "NO32", b.Jobs[0].StaffNo)
}

// TestPERSelf0003NoScope 没有角色、没有业务范围、没有选账的员工照样能读。
func TestPERSelf0003NoScope(t *testing.T) {
	w := newSelfWorld0003(t)
	token := w.worker(31, 0)
	a, err := w.auth.Resolve(w.ctx, token)
	require.NoError(t, err)
	require.Empty(t, a.Roles)
	require.Zero(t, a.BookID)
	require.Len(t, w.read(token).Jobs, 1)
	// 开启选账后仍不要求先选账套。
	w.auth.EnableBookSelection()
	require.Len(t, w.read(token).Jobs, 1)
}

// TestPERSelf0003Entry 入职专用账号待入职时拒绝，正式入职后能读，会话用途始终不变。
func TestPERSelf0003Entry(t *testing.T) {
	w := newSelfWorld0003(t)
	w.person(31, "person31", "合成员工31")
	name, binding := w.account(31, "person31")
	w.dedicate(31, binding)
	token := w.login(name)
	// 有档案但没有工作，以及工作还没到生效日，都算待入职。
	w.waiting(token)
	job := w.job(31, 31, 0)
	w.db.HcmPerEmployment.UpdateOneID(job).SetValidFrom(w.day.AddDate(0, 0, 5)).ExecX(w.ctx)
	w.waiting(token)
	w.db.HcmPerEmployment.UpdateOneID(job).SetValidFrom(w.day.AddDate(0, -1, 0)).ExecX(w.ctx)
	require.Equal(t, "NO31", w.read(token).Jobs[0].StaffNo)
	ready, err := DedicatedProfile(w.ctx, w.auth, token)
	require.NoError(t, err)
	require.True(t, ready)
	// 能读本人资料不等于取得普通会话。
	_, err = w.auth.Resolve(w.ctx, token)
	require.ErrorIs(t, err, identity.ErrUnauthenticated)
}

// TestPERSelf0003EntryNormal 普通会话不走专用账号的菜单判断，避免借此绕过原有身份检查。
func TestPERSelf0003EntryNormal(t *testing.T) {
	w := newSelfWorld0003(t)
	ready, err := DedicatedProfile(w.ctx, w.auth, w.worker(31, 0))
	require.NoError(t, err)
	require.False(t, ready)
}

// TestPERSelf0003Unlinked 没有绑定、绑定了但没有建档，都是正常结果，不是错误。
func TestPERSelf0003Unlinked(t *testing.T) {
	w := newSelfWorld0003(t)
	for id, key := range map[uint32]string{31: "", 32: "没有建档"} {
		name, _ := w.account(id, key)
		got := w.read(w.login(name))
		require.Equal(t, MyProfile{Jobs: []MyProfileJob{}}, got)
		raw, err := json.Marshal(got)
		require.NoError(t, err)
		require.JSONEq(t, `{"linked":false,"name":"","jobs":[]}`, string(raw))
	}
	// 其他企业的同名人员键不算本人档案。
	w.db.HcmPerPerson.Create().SetID(90).SetTenantID(2).SetOriginBookID(8).SetRevisionID(4).SetPersonKey("没有建档").SetPersonNo("90").
		SetDisplayName("外企业人员").SetState("ACTIVE").SetProofRef("proof").ExecX(w.ctx)
	require.False(t, w.read(w.login("self32")).Linked)
}

// TestPERSelf0003Companies 两家公司分两组，工号各用各的，离开一家后只剩另一家。
func TestPERSelf0003Companies(t *testing.T) {
	w := newSelfWorld0003(t)
	token := w.worker(31, 1)
	w.job(30, 31, 0)
	got := w.read(token)
	require.Len(t, got.Jobs, 2)
	// 先入职的排在前面。
	require.Equal(t, []string{"合成公司0", "NO30"}, []string{got.Jobs[0].Company, got.Jobs[0].StaffNo})
	require.Equal(t, []string{"合成公司1", "NO31"}, []string{got.Jobs[1].Company, got.Jobs[1].StaffNo})
	w.exit(30, 8, w.day.AddDate(0, 0, -5))
	got = w.read(token)
	require.Len(t, got.Jobs, 1)
	require.Equal(t, "NO31", got.Jobs[0].StaffNo)
	// 最后一份工作也结束后只剩姓名。
	w.db.HcmPerEmployment.UpdateOneID(31).SetValidUntil(w.day.AddDate(0, 0, -5)).ExecX(w.ctx)
	require.Equal(t, MyProfile{Linked: true, Name: "合成员工31", Jobs: []MyProfileJob{}}, w.read(token))
}

// TestPERSelf0003Future 未生效的调店、转状态、改用工类型和离职安排都不显示。
func TestPERSelf0003Future(t *testing.T) {
	w := newSelfWorld0003(t)
	token := w.worker(31, 0)
	before, later := w.read(token), w.day.AddDate(0, 0, 5)
	w.db.HcmPerSegment.Update().Where(hcmpersegment.EmploymentID(31)).SetValidUntil(later).ExecX(w.ctx)
	w.segment(31, 8, 12, later)
	w.db.HcmPerTerm.Update().Where(hcmperterm.EmploymentID(31)).SetValidUntil(later).ExecX(w.ctx)
	for axis, value := range map[string]string{"STATUS": "PROBATION", "RELATION": "PART"} {
		w.db.HcmPerTerm.Create().SetTenantID(1).SetOriginBookID(8).SetRevisionID(5).SetEmploymentID(31).SetAxis(axis).
			SetValueKey(value).SetProofRef("proof").SetValidFrom(later).ExecX(w.ctx)
	}
	w.exit(31, 8, later)
	require.Equal(t, before, w.read(token))
}

// TestPERSelf0003Supervisor 上级只给姓名，没设就留空，上级档案归并后显示保留的那一份。
func TestPERSelf0003Supervisor(t *testing.T) {
	w := newSelfWorld0003(t)
	token := w.worker(31, 0)
	require.Empty(t, w.read(token).Jobs[0].Supervisor)
	w.person(50, "boss", "合成上级旧名")
	w.person(51, "boss-kept", "合成上级")
	w.db.HcmPerSegment.Update().Where(hcmpersegment.EmploymentID(31)).SetSupervisorID(50).ExecX(w.ctx)
	require.Equal(t, "合成上级旧名", w.read(token).Jobs[0].Supervisor)
	w.db.HcmPerPerson.UpdateOneID(50).SetState("MERGED").SetCanonicalID(51).ExecX(w.ctx)
	require.Equal(t, "合成上级", w.read(token).Jobs[0].Supervisor)
}

// TestPERSelf0003Merged 档案多次归并后显示保留的姓名，原档案名下的工作仍算本人的。
func TestPERSelf0003Merged(t *testing.T) {
	w := newSelfWorld0003(t)
	token := w.worker(31, 0)
	w.person(41, "middle", "合成中间档案")
	w.person(42, "kept", "合成保留档案")
	w.db.HcmPerPerson.UpdateOneID(31).SetState("MERGED").SetCanonicalID(41).ExecX(w.ctx)
	w.db.HcmPerPerson.UpdateOneID(41).SetState("MERGED").SetCanonicalID(42).ExecX(w.ctx)
	w.job(43, 42, 1)
	got := w.read(token)
	require.Equal(t, "合成保留档案", got.Name)
	require.Len(t, got.Jobs, 2)
	require.Equal(t, "NO31", got.Jobs[0].StaffNo)
}

// TestPERSelf0003Conflict 归并断开、成环或指向无效档案时，与没有档案的回答完全一样。
func TestPERSelf0003Conflict(t *testing.T) {
	for name, link := range map[string]func(*selfWorld0003){
		"断开": func(w *selfWorld0003) { w.db.HcmPerPerson.UpdateOneID(31).SetState("MERGED").ExecX(w.ctx) },
		"缺目标": func(w *selfWorld0003) {
			w.db.HcmPerPerson.UpdateOneID(31).SetState("MERGED").SetCanonicalID(99).ExecX(w.ctx)
		},
		"成环": func(w *selfWorld0003) {
			w.person(41, "loop", "合成循环档案")
			w.db.HcmPerPerson.UpdateOneID(31).SetState("MERGED").SetCanonicalID(41).ExecX(w.ctx)
			w.db.HcmPerPerson.UpdateOneID(41).SetState("MERGED").SetCanonicalID(31).ExecX(w.ctx)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newSelfWorld0003(t)
			token := w.worker(31, 0)
			link(w)
			require.Equal(t, MyProfile{Jobs: []MyProfileJob{}}, w.read(token))
		})
	}
}

// TestPERSelf0003Withdrawn 停用、改密码后下一次读取被拒绝，解绑后重新登录只得到没有关联。
func TestPERSelf0003Withdrawn(t *testing.T) {
	w := newSelfWorld0003(t)
	refused := func(token string) {
		t.Helper()
		got, err := ReadMyProfile(w.ctx, w.auth, token)
		require.ErrorIs(t, err, identity.ErrUnauthenticated)
		require.Empty(t, got.Name)
	}
	off, changed := w.worker(31, 0), w.worker(32, 0)
	w.db.User.UpdateOneID(31).SetStatus("DISABLED").ExecX(w.ctx)
	refused(off)
	hash, err := password.NewBCryptCrypto(4).Encrypt("合成新口令")
	require.NoError(t, err)
	w.db.UserCredential.Update().SetCredential(hash).ExecX(w.ctx)
	refused(changed)
	// 解除绑定同样使原令牌失效，重新登录后不再关联任何人。
	w.person(33, "person33", "合成员工33")
	name, binding := w.account(33, "person33")
	token := w.login(name)
	w.db.HcmPersonBinding.UpdateOneID(binding).SetEndedAt(time.Now()).ExecX(w.ctx)
	refused(token)
	require.False(t, w.read(w.login(name)).Linked)
}
