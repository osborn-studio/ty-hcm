// 逐项核验接替旧识别核验后，继续检查撤权、重放、人工说明和原始读数。
package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// TestPER0022VerifyRevoked 已看过原件也不能在撤权后通过核验。
func TestPER0022VerifyRevoked(t *testing.T) {
	o := prepareItem36(t)
	q := itemRequest36(itemTarget36(t, o), "name", 1)
	q["readKey"] = viewKey36(t, o)
	revokeEntry(t, o.fixture, o.readerID(t), o.verifyGrant)
	assertDenied22(t, o, q)
}

// assertDenied22 只允许统一的拒绝提示，响应任何位置都不得回显合成敏感片段。
func assertDenied22(t *testing.T, o *originals21, q object) {
	t.Helper()
	private := []string{"合成人员甲", "110101199001011234", "6222000000000000001", "敏感", "内部原因"}
	q["explanation"] = strings.Join(private, " ")
	reply := o.reader.call(t, verifyPath+"item/verify", q, 403)
	require.Equal(t, "PER_FORBIDDEN", reply["reason"])
	require.Equal(t, "当前账套无此权限", reply["message"])
	// 连同错误详情一起检查，失败时不打印回包。
	raw, err := json.Marshal(reply)
	ensure(t, err)
	for _, part := range private {
		if bytes.Contains(raw, []byte(part)) {
			t.Fatal("撤权响应泄露了核验输入")
		}
	}
	require.Zero(t, o.db.Client.HcmPerReview.Query().CountX(identity22(t, o.reader)))
}

// TestPER0022PendingRevoked 取图后、识别结束前撤销原件用途，已展示凭据不能代替当前权限。
func TestPER0022PendingRevoked(t *testing.T) {
	v := setupVerification22(t)
	j := v.job(t, per.IDName)
	repo, err := v.platform.PersonnelRecognitionRepo(v.ctx, "synthetic")
	ensure(t, err)
	lease, err := repo.Claim(v.ctx, j)
	ensure(t, err)
	raw, err := repo.Photo(v.ctx, lease)
	ensure(t, err)
	clear(raw)
	// 先完成展示，再撤权，避免由缺少展示凭据导致拒绝。
	withVerifyForm36(t, v.originals21, func() {
		q := v.nameRequest22(t, j)
		revokeRecognition22(t)
		assertDenied22(t, v.originals21, q)
	})
	require.Equal(t, "PROCESSING", v.db.Client.HcmPerRecognition.Query().OnlyX(v.ctx).State)
}

// TestPER0022VerifyConflict 逐项确认同号异义冲突且原受理仍可重放。
func TestPER0022VerifyConflict(t *testing.T) {
	o := prepareItem36(t)
	q := itemRequest36(itemTarget36(t, o), "identity.expiry", 1)
	q["readKey"], q["explanation"] = viewKey36(t, o), "已与本人核实合成证件有效期"
	first := o.reader.call(t, verifyPath+"item/verify", q, 200)
	// 普通布尔字段沿用正式退回请求的省略编码，过期选择则显式传值。
	for key, change := range map[string]func(object){
		"退回":   func(q object) { delete(q, "pass"); delete(q, "verified") },
		"未核实":  func(q object) { delete(q, "verified") },
		"过期结论": func(q object) { q["expired"] = true },
		"代次":   func(q object) { q["generation"] = 2 },
	} {
		t.Run(key, func(t *testing.T) {
			changed := maps.Clone(q)
			change(changed)
			got := o.reader.call(t, verifyPath+"item/verify", changed, 409)
			require.Equal(t, "PER_CONFLICT", got["reason"])
		})
	}
	// 确认失败请求均未覆盖原核验。
	assertReplay36(t, first, o.reader.call(t, verifyPath+"item/verify", q, 200))
}

// nameRequest22 每次重新读取当前页面版本并取得独立原件展示凭据。
func (v *verification22) nameRequest22(t *testing.T, j per.PhotoRequest) object {
	t.Helper()
	q := itemRequest36(itemTarget36(t, v.originals21), "name", j.Generation)
	q["readKey"] = viewKeyForAsset36(t, v.originals21, j.Asset, j.Edition)
	return q
}

// TestPER0022MismatchDecision 不一致由人工说明后通过，同代即便换新请求号和展示凭据也不能再核。
func TestPER0022MismatchDecision(t *testing.T) {
	v := setupVerification22(t)
	j := v.job(t, per.IDName)
	v.readForVerify36(t, j, per.Observation{Text: "另一合成姓名"}, per.Different)
	const reason = "对照合成原件确认姓名发生识别误读"
	withVerifyForm36(t, v.originals21, func() {
		q := v.nameRequest22(t, j)
		v.reader.call(t, verifyPath+"item/verify", q, 400)
		q["explanation"] = reason
		v.reader.call(t, verifyPath+"item/verify", q, 200)
		// 排除旧页面版本和旧展示凭据导致的冲突。
		again := v.nameRequest22(t, j)
		again["explanation"] = reason
		require.NotEqual(t, q["requestId"], again["requestId"])
		got := v.reader.call(t, verifyPath+"item/verify", again, 409)
		require.Equal(t, "PER_CONFLICT", got["reason"])
		v.checkMismatch22(t, j, reason)
	})
}

// checkMismatch22 识别不一致与人工通过应分别保留，不能互相覆盖。
func (v *verification22) checkMismatch22(t *testing.T, j per.PhotoRequest, reason string) {
	t.Helper()
	auto := v.db.Client.HcmPerRecognition.Query().OnlyX(v.ctx)
	require.Equal(t, j.Asset, auto.AssetID)
	require.Equal(t, j.Basis, auto.BasisDigest)
	require.Equal(t, "DONE", auto.State)
	require.NotNil(t, auto.ResultSecretID)
	require.Equal(t, "不一致", *auto.Verdict)
	// 同一代只保留第一次核验的结论、经办、时间和说明。
	row := v.db.Client.HcmPerReview.Query().OnlyX(v.ctx)
	require.Equal(t, j.Generation, row.Generation)
	require.Equal(t, "PASSED", row.State)
	require.Equal(t, "READ", *row.PhotoState)
	require.Equal(t, "CONFIRMED", *row.Verdict)
	require.NotNil(t, row.DecidedAt)
	require.False(t, row.DecidedAt.IsZero())
	require.NotNil(t, row.ReasonRef)
	v.checkNote22(t, row, reason)
}

// checkNote22 核对实际命令的密封说明，按经办人的当前登录身份从资料仓储查阅。
func (v *verification22) checkNote22(t *testing.T, row *ent.HcmPerReview, reason string) {
	t.Helper()
	note := v.db.Client.HcmPerSecret.GetX(v.ctx, *row.ReasonRef)
	require.Equal(t, "REASON", note.Item)
	require.Equal(t, row.CommandID, *note.CommandID)
	require.NotNil(t, note.Cipher)
	require.NotEmpty(t, *note.Cipher)
	require.False(t, bytes.Contains(*note.Cipher, []byte(reason)))
	// 解封后只比较实际说明，失败不打印正文。
	raw := v.readNote22(t, row, note)
	defer clear(raw)
	var body map[string]string
	ensure(t, json.Unmarshal(raw, &body))
	if body["reason"] != reason {
		t.Fatal("经办回读的说明与实际提交不符")
	}
}

// readNote22 合成授权只认可本次核验人、本单姓名说明和实际核验命令，仍走资料锁、期限和查阅留痕。
func (v *verification22) readNote22(t *testing.T, row *ent.HcmPerReview, note *ent.HcmPerSecret) []byte {
	t.Helper()
	repo, err := v.platform.PersonnelRecognitionRepo(v.ctx, "synthetic")
	ensure(t, err)
	store := repo.Store
	ref := data.SecretRef{ID: note.ID, UID: note.UID, Version: note.Version, Tenant: note.TenantID, Item: note.Item}
	scope := fmt.Sprintf("entry/%d/reason/name", v.d.RevisionID)
	q := data.SecretRead{Ref: ref, Book: row.BookID, Scope: scope, User: int64(store.Session.UserID), Binding: row.BindingID, Purpose: "DETAIL"}
	// 仅在本次用例的仓储副本中授予这一笔说明的读权。
	store.Authorize = func(ctx context.Context, tx *ent.Tx, request data.SecretRead) (string, error) {
		doc := tx.HcmPerDocket.GetX(ctx, v.d.ID)
		if request != q || doc.OwnerBindingID != row.BindingID || doc.OwnerMember != row.MemberID || int64(store.Session.MembershipID) != row.MemberID {
			return "", roles.ErrForbidden
		}
		return tx.HcmCommand.GetX(ctx, row.CommandID).RequestDigest, nil
	}
	raw, err := store.Read(v.ctx, q)
	ensure(t, err)
	return raw
}
