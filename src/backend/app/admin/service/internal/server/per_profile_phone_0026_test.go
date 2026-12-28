// 从全新启用名单和本人正式入职出发，验证手机号直改与跨公司使用范围。
package server_test

import (
	"crypto/rand"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent"
	ch "go-wind-admin/app/admin/service/internal/data/ent/hcmperchange"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperprofile"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	"strings"
	"testing"
)

// profilePath26 独立接口不接受身份或账套覆盖参数。
const profilePath26 = "enterprise-personnel-profile/"

// phoneCatalog26 仅配置在职改电话，不从入职、核对或管理员身份推导权限。
func phoneCatalog26(rows []object) []object {
	fields := object{"phone": []string{"read", "write"}}
	profile := object{"fields": fields, "states": []string{"ACTIVE"}}
	return append(rows, object{"id": "per.phone_edit", "name": "修改手机", "resource": "personnel", "action": "phone_edit", "profile": profile, "objects": rows[0]["objects"]})
}

// current26 只读真实在职员工的现行版本，保留原始记录供核对。
func (x *formal0037) current26(t *testing.T, person int64, field string) *ent.HcmPerProfile {
	t.Helper()
	return x.db.Client.HcmPerProfile.Query().Where(p.PersonID(person), p.FieldCode(field), p.ActiveUntilIsNil()).OnlyX(x.ctx)
}

// TestPER0026FormalPhone 两家公司共用一份现值，授权、工作或原件版本变化会废弃旧页面。
func TestPER0026FormalPhone(t *testing.T) {
	x := startFormalWith0037(t, formalOptions0037{Extend: phoneCatalog26})
	one := x.employ0037(t, formalApplicant0037{})
	old := x.current26(t, one.PersonID, "PHONE")
	read := object{"personId": fmt.Sprint(one.PersonID), "field": "PHONE"}
	x.reader.call(t, profilePath26+"basis", read, 403)
	perDirect(t, x.fixture, x.maker.User.UserID, "phone_edit")
	before := x.reader.call(t, profilePath26+"basis", read, 200)
	// 第二份工作增加后，原页面不能提交。其他 HR 没有直改权。
	two := x.employ0037(t, formalApplicant0037{Company: "co2", Existing: one.PersonID})
	in := object{"personId": read["personId"], "requestId": rand.Text(), "basis": before["basis"], "region": "86", "phone": "139-0000-9988", "reason": "本人到店更新"}
	x.checker.call(t, profilePath26+"phone", in, 403)
	x.reader.call(t, profilePath26+"phone", in, 409)
	require.Equal(t, old.ID, x.current26(t, one.PersonID, "PHONE").ID)
	now := x.reader.call(t, profilePath26+"basis", read, 200)
	require.NotEqual(t, before["basis"], now["basis"])
	in["basis"], in["requestId"] = now["basis"], rand.Text()
	x.changePhone26(t, in, old, []int64{one.ID, two.ID})
}

// changePhone26 要求一次新写、同键原结果、不同意图拒绝且不创建任何审批。
func (x *formal0037) changePhone26(t *testing.T, in object, old *ent.HcmPerProfile, works []int64) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	revisions := db.HcmRevision.Query().CountX(ctx)
	out := x.reader.call(t, profilePath26+"phone", in, 200)
	require.Equal(t, "APPLIED", out["state"])
	require.NotContains(t, fmt.Sprint(out), "13900009988")
	require.True(t, strings.HasSuffix(fmt.Sprint(out["masked"]), "9988"))
	require.Equal(t, out, x.reader.call(t, profilePath26+"phone", in, 200))
	// 幂等键不能承载第二个号码，重试也不能产生多余版本。
	in["phone"] = "13800000077"
	x.reader.call(t, profilePath26+"phone", in, 409)
	require.Equal(t, revisions, db.HcmRevision.Query().CountX(ctx))
	now := x.current26(t, old.PersonID, "PHONE")
	require.Equal(t, old.Edition+1, now.Edition)
	require.Nil(t, now.RevisionID)
	require.NotEqual(t, *old.SecretID, *now.SecretID)
	x.phoneUses26(t, now, works)
}

// phoneUses26 核对两份在职用途，命令、变更、事件均指向这一次采用。
func (x *formal0037) phoneUses26(t *testing.T, now *ent.HcmPerProfile, works []int64) {
	t.Helper()
	db, ctx := x.db.Client, x.ctx
	uses := db.HcmPerRetention.Query().Where(u.ProfileID(now.ID), u.State("OPEN")).AllX(ctx)
	var ids []int64
	// 只给真实工作新建现用关系。
	for _, row := range uses {
		ids = append(ids, *row.EmploymentID)
	}
	require.ElementsMatch(t, works, ids)
	part := db.HcmPerChange.Query().Where(ch.CommandID(now.CommandID), ch.ObjectID(now.ID)).OnlyX(ctx)
	event := db.HcmEvent.GetX(ctx, part.EventID)
	require.NotNil(t, event.CommandID)
	require.Equal(t, now.CommandID, *event.CommandID)
	require.NotContains(t, string(event.Details), "本人到店更新")
	require.NotContains(t, string(event.Details), "13900009988")
}
