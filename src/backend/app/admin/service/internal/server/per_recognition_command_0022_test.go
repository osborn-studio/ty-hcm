// 用真实经办人和不同来源的合成照片验证新逐项核验命令、重放与请求校验。
package server_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/per"
)

// TestPER0022Receipt 提交后丢弃回包，同号重放回读原受理，改说明同号冲突。
func TestPER0022Receipt(t *testing.T) {
	v := setupVerification22(t)
	j := v.job(t, per.IDType)
	withVerifyForm36(t, v.originals21, func() {
		key := viewKeyForAsset36(t, v.originals21, j.Asset, j.Edition)
		req := itemRequest36(itemTarget36(t, v.originals21), "identity.kind", j.Generation)
		req["requestId"], req["readKey"], req["explanation"] = "review-receipt", key, "合成说明"
		first := v.reader.call(t, verifyPath+"item/verify", req, 200)
		// 规范化说明不改受理，回执仍指向同一页面版本。
		req["explanation"] = "  合成说明  "
		again := v.reader.call(t, verifyPath+"item/verify", req, 200)
		if fmt.Sprint(again["target"]) != fmt.Sprint(first["target"]) {
			t.Fatal("重放未返回原受理版本")
		}
		// 同号改说明必须冲突，不能覆盖原核验。
		req["explanation"] = "合成说明改"
		v.reader.call(t, verifyPath+"item/verify", req, 409)
	})
	checkCommand22(t, v, j, "合成说明")
}

// checkCommand22 核验命令、来源、密封说明和事件不含明文。
func checkCommand22(t *testing.T, v *verification22, j per.PhotoRequest, reason string) {
	t.Helper()
	db, ctx := v.db.Client, v.ctx
	row := db.HcmPerReview.Query().Where(hcmperreview.Kind("FIELD")).OnlyX(ctx)
	photo := db.HcmPerSecret.GetX(ctx, v.file.Secret)
	source := db.HcmCommand.GetX(ctx, *photo.CommandID)
	if row.CommandID == source.ID || row.SourceKey == nil || *row.SourceKey != fmt.Sprintf("ASSET/%d/%d", j.Asset, j.Edition) {
		t.Fatal("核验借用上传命令或丢失照片来源")
	}
	cmd := db.HcmCommand.Query().Where(hcmcommand.RequestKey("review-receipt")).OnlyX(ctx)
	note := db.HcmPerSecret.GetX(ctx, *row.ReasonRef)
	binding := db.HcmPersonBinding.GetX(ctx, row.BindingID)
	actor := fmt.Sprintf("u:%d:m:%d:b:%d", binding.UserID, row.MemberID, row.BindingID)
	// 新入口命令动作、身份、摘要和说明归属均不得沿用旧照片核验命令。
	if cmd.ActorKey != actor || cmd.ID != row.CommandID || cmd.ActionCode != "PER_VERIFY_verify" ||
		len(cmd.RequestDigest) != 64 || cmd.ResultRef != fmt.Sprint(v.d.RevisionID) || note.CommandID == nil || *note.CommandID != cmd.ID {
		t.Fatal("核验身份、命令、摘要或说明归属不正确")
	}
	e := db.HcmEvent.Query().Where(hcmevent.CommandID(cmd.ID)).OnlyX(ctx)
	if e.TraceID != cmd.TraceID || e.ActorKey != cmd.ActorKey || bytes.Contains(e.Details, []byte(reason)) {
		t.Fatal("核验事件与办理不符或泄漏说明")
	}
}

// TestPER0022VerifyRequest 无效请求标识不产生命令或核验记录。
func TestPER0022VerifyRequest(t *testing.T) {
	v := setupVerification22(t)
	j := v.job(t, per.IDType)
	withVerifyForm36(t, v.originals21, func() {
		key := viewKeyForAsset36(t, v.originals21, j.Asset, j.Edition)
		ctx, db := v.ctx, v.db.Client
		before := db.HcmCommand.Query().CountX(ctx)
		for _, raw := range []string{"", "bad key", strings.Repeat("a", 129), "无效"} {
			req := itemRequest36(itemTarget36(t, v.originals21), "identity.kind", j.Generation)
			req["requestId"], req["readKey"], req["explanation"] = raw, key, "合成说明"
			v.reader.call(t, verifyPath+"item/verify", req, 400)
		}
		// 无效请求不得留下受理或核验。
		if db.HcmCommand.Query().CountX(ctx) != before || db.HcmPerReview.Query().ExistX(ctx) {
			t.Fatal("无效请求仍受理")
		}
	})
}
