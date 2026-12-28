// 本人入口通过正式 HTTP 办理，数据库仅核对落账结果。
package server_test

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperentryaccess"
	"go-wind-admin/app/admin/service/internal/identity"
	"strconv"
	"testing"
)

// TestPER0035EditionHTTP 客户端不算版，重新登录后仍可从合件换两面再换回。
func TestPER0035EditionHTTP(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	v, f := x.selfOpen0035(t, x.register0037(t))
	v.selfSave0037(t, f, x.person.details0037())
	// 只从合件响应取原件号，最后核对所有旧件状态。
	var ids []int64
	for _, kind := range []string{"ID_BOTH", "ID_FRONT", "ID_BACK", "ID_BOTH", "ID_BACK", "ID_FRONT", "ID_BOTH"} {
		done := v.photoWithoutEdition0035(t, f, kind)
		id, err := strconv.ParseInt(done["assetId"].(string), 10, 64)
		require.NoError(t, err)
		ids = append(ids, id)
		if len(ids) == 1 {
			f = x.relogin0035(t, v)
		}
	}
	require.Equal(t, int64(3), x.db.Client.HcmPerAsset.GetX(v.ctx, ids[6]).Edition)
	require.Equal(t, 6, x.db.Client.HcmPerAsset.Query().Where(hcmperasset.IDIn(ids...), hcmperasset.SupersededAtNotNil()).CountX(v.ctx))
}

// relogin0035 只用登录口令和已核账号重新建立本人会话。
func (x *formal0037) relogin0035(t *testing.T, v *intake0035) *fixture {
	t.Helper()
	a := x.db.Client.HcmPerEntryAccess.Query().Where(hcmperentryaccess.CaseID(v.d.CaseID), hcmperentryaccess.BindingIDNotNil()).OnlyX(v.ctx)
	return x.selfLogin0037(t, v, identity.EntryScope{User: uint32(a.UserID)})
}

// photoWithoutEdition0035 三个阶段只提交页面已知的定位、槽位和文件属性。
func (v *intake0035) photoWithoutEdition0035(t *testing.T, f *fixture, kind string) object {
	t.Helper()
	view := v.selfRead0037(t, f)
	raw := draftImage(t)
	base := object{"caseId": view["caseId"], "revision": view["revision"], "epoch": view["epoch"], "version": view["version"], "requestId": rand.Text(),
		"category": kind, "sequence": 1, "extension": "png", "size": strconv.Itoa(len(raw)), "digest": fmt.Sprintf("%x", sha256.Sum256(raw))}
	f.call(t, "my-entry/photo", selfPhase0037(base, "BEGIN"), 200)
	v.selfPhotoParts0037(t, f, base, raw)
	return f.call(t, "my-entry/photo", selfPhase0037(base, "ATTACH"), 200)
}
