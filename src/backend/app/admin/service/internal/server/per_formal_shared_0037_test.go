// 同一本人到第二家公司时，重新核对本人的证件和原账号，不能再开户或建人。
package server_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"go-wind-admin/app/admin/service/internal/identity"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// known0037 原账号由第一单的受理结果取得，指向原本人的实际绑定。
type known0037 struct {
	person *ent.HcmPerPerson // 确认过的人员
	source *ent.HcmPerDocket // 已生效的首次原单
	owner  data.EntryOwner   // 原账号与绑定
}

// existing0037 既有人员选项只选择原证件的来源，仍须在发单事务重新核对。
func (x *formal0037) existing0037(t *testing.T) {
	t.Helper()
	x.prior = nil
	if x.person.Existing == 0 {
		return
	}
	x.prior = x.known0037(t, x.person.Existing)
	p := x.prior.person
	x.person.Subject, x.person.Login, x.person.Name = p.PersonKey, "", ""
}

// known0037 按已生效原单取人员、来源和本人账号，发单和授权共用同一核实。
func (x *formal0037) known0037(t *testing.T, id int64) *known0037 {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	p := db.HcmPerPerson.GetX(ctx, id)
	d := db.HcmPerDocket.Query().Where(hcmperdocket.RevisionID(p.RevisionID), hcmperdocket.PersonID(p.ID), hcmperdocket.Stage("APPLIED")).OnlyX(ctx)
	a := db.HcmPerEntryAccess.Query().Where(hcmperentryaccess.CaseID(d.CaseID), hcmperentryaccess.BindingIDNotNil()).OnlyX(ctx)
	// 既有绑定必须属于当前人员，账号代次由平台再次核准。
	b := db.HcmPersonBinding.GetX(ctx, *a.BindingID)
	require.Equal(t, p.PersonKey, b.PersonKey)
	require.Nil(t, b.EndedAt)
	epoch := db.HcmAccountEpoch.GetX(ctx, a.UserID)
	return &known0037{person: p, source: d, owner: data.EntryOwner{User: uint32(a.UserID), Member: uint32(a.MemberID), Binding: b.ID, Epoch: epoch.Version}}
}

// account0037 原账号与开户用同一企业锁，不能按姓名推断归属。
func account0037(g data.EntryRegistration) roles.AccountOperation {
	op := roles.AccountOperation{Write: true, Username: g.Login}
	if g.Owner != nil {
		op.TargetID = g.Owner.User
	}
	return op
}

// identify0037 仅在当前企业已核实的证件强命中唯一人员根时使用原账号。
func (x *formal0037) identify0037(tx *ent.Tx, a *data.EntryRegistration) error {
	if x.prior == nil {
		return nil
	}
	d := x.prior.source
	o := &originals21{approvalEnv: x.approvalEnv, store: x.store, d: d}
	o.store.Uses = data.UseGuard{Clock: o, Scopes: o.scopes}
	q, err := o.store.EntryCandidate(x.ctx, tx, d)
	if err != nil {
		return fmt.Errorf("原件匹配 %w", err)
	}
	// 不采信选项指定的人员号，以登记人的现行证件和核定人员根为准。
	rows, err := data.LockCandidates(x.ctx, tx, q)
	if err != nil {
		return err
	}
	return x.prior.confirm0037(rows, a)
}

// confirm0037 合并后的历史强命中也必须落在同一个人。
func (k *known0037) confirm0037(rows []perstore.Candidate, a *data.EntryRegistration) error {
	for _, v := range rows {
		if !v.Strong {
			continue
		}
		if v.Root != k.person.ID || v.Owner != a.Subject {
			return roles.ErrConflict
		}
		a.VerifiedRef = fmt.Sprintf("PER-ENTRY-%d", k.source.RevisionID)
	}
	if a.VerifiedRef == "" {
		return roles.ErrConflict
	}
	return nil
}

// loginKnown0037 重新登录原账号，只能凭平台认可的本次入口提交。
func (v *intake0035) loginKnown0037(t *testing.T, user uint32, password string) identity.EntryScope {
	t.Helper()
	db, ctx := v.db.Client, v.ctx
	auth := identity.New(db, v.key)
	login := db.User.GetX(ctx, user).Username
	token, err := auth.Login(ctx, *login, password)
	ensure(t, err)
	action := "SUBMIT"
	if v.d.FillMode == "PROXY" {
		action = "CONFIRM"
	}
	session, err := auth.EntrySession(ctx, token.Access, v.d.CaseID, action)
	ensure(t, err)
	require.Equal(t, user, session.User)
	return session
}

// session0037 新账号只启用一次，原账号重登本单时沿用隔离库内首次启用的随机口令。
func (x *formal0037) session0037(t *testing.T, v *intake0035) identity.EntryScope {
	t.Helper()
	if x.logins == nil {
		x.logins = map[string]string{}
	}
	key := v.d.SubjectKey
	if x.prior != nil {
		return v.loginKnown0037(t, x.prior.owner.User, x.logins[key])
	}
	x.logins[key] = newAccountInput(t, v.fixture)["password"].(string)
	return v.activate0037(t, x.maker.User.UserID, x.logins[key])
}

// reuse0037 锁内回读现值，只允许确认姓名、证件、手机和本人卡的现版。
func (v *intake0035) reuse0037(t *testing.T, s identity.EntryScope) data.EntryMaterials {
	t.Helper()
	ctx := v.ctx
	var f data.EntryForm
	ensure(t, roles.AttemptTransaction(ctx, v.db.Client, func(tx *ent.Tx) error {
		if _, err := roles.LockPersonnel(ctx, tx, v.store.Session, roles.AccountOperation{}); err != nil {
			return err
		}
		var err error
		f, err = data.LoadEntryForm(ctx, tx, s, time.Now().UTC())
		return err
	}).Err)
	v.d = v.db.Client.HcmPerDocket.GetX(ctx, v.d.ID)
	// 不再输入个人资料，照片按新单权限另行补交。
	w := data.SelfWrite{Session: s, Target: f.Target, Store: v.store, Confirm: map[string]int64{}}
	for key := range (formalApplicant0037{}).details0037() {
		require.False(t, f.CanEdit(key))
		require.True(t, f.Content.SharedConfirmation(key), key)
		w.Confirm[key] = f.Content.Fields[key].Edition
	}
	return data.EntryMaterials{Store: v.store, Write: w, Command: v.command(t, "PER_SELF_SAVE").ID}
}

// TestPER0037FormalShared 两家公司、同一名在职员工，两份独立雇佣，不得另发人员号或改变共用资料现值。
func TestPER0037FormalShared(t *testing.T) {
	x := startFormal0037(t)
	first := x.employ0037(t, formalApplicant0037{})
	db, ctx := x.db.Client, x.ctx
	profiles := db.HcmPerProfile.Query().Where(hcmperprofile.PersonID(first.PersonID))
	ids := profiles.Clone().IDsX(ctx)
	users, people := db.User.Query().CountX(ctx), db.HcmPerPerson.Query().CountX(ctx)
	second := x.employ0037(t, formalApplicant0037{Company: "co2", Existing: first.PersonID})
	require.Equal(t, first.PersonID, second.PersonID)
	require.NotEqual(t, first.ID, second.ID)
	require.Equal(t, "co1", first.EmployerKey)
	require.Equal(t, "co2", second.EmployerKey)
	// 同一账套两份工作，仍然只有原来的账号和四项现值。
	require.Equal(t, first.OriginBookID, second.OriginBookID)
	require.Equal(t, users, db.User.Query().CountX(ctx))
	require.Equal(t, people, db.HcmPerPerson.Query().CountX(ctx))
	require.Len(t, ids, 4)
	require.ElementsMatch(t, ids, profiles.IDsX(ctx))
	x.checkWorkUses0037(t, second, ids)
}

// added0037 只有新人办理才生成新档案。
func (x *formal0037) added0037() int {
	if x.prior != nil {
		return 0
	}
	return 1
}

// number0037 复用同一人原号，首次建档才消费全企业下一号。
func (x *formal0037) number0037() string {
	if x.prior != nil {
		return x.prior.person.PersonNo
	}
	return fmt.Sprintf("P%06d", 37+x.people)
}

// checkWorkUses0037 核对新用工只新增四项本人现值用途，不能继承旧公司照片。
func (x *formal0037) checkWorkUses0037(t *testing.T, j *ent.HcmPerEmployment, ids []int64) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	rows := db.HcmPerRetention.Query().Where(hcmperretention.EmploymentID(j.ID), hcmperretention.ProfileIDNotNil()).AllX(ctx)
	var current []int64
	for _, r := range rows {
		require.Equal(t, j.EmployerKey, *r.CompanyKey)
		require.Equal(t, "OPEN", r.State)
		current = append(current, *r.ProfileID)
	}
	require.ElementsMatch(t, ids, current)
	// 本次上传的证件和银行卡图片须分别归新单。
	next := db.HcmPerDocket.Query().Where(hcmperdocket.RevisionID(j.RevisionID)).OnlyX(ctx)
	var f data.FormContent
	ensure(t, json.Unmarshal(next.Form, &f))
	for _, image := range []int64{f.Originals.Files[0].Secret, f.Card.Secret} {
		require.Equal(t, &next.CaseID, db.HcmPerSecret.GetX(ctx, image).CaseID)
	}
}
