// 用真实经办人和不同来源的合成照片验证核验命令及重放。
package server_test

import (
	"bytes"
	"fmt"
	"testing"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperchange"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/service"
)

// TestPER0022Receipt 提交后丢弃回包，重新取得核验服务并用原请求回读。
func TestPER0022Receipt(t *testing.T) {
	v := setupVerification22(t)
	j := v.job(t, per.IDType)
	d := per.PhotoReview{RequestKey: "review-receipt", Checked: true, Choice: "RETURN", Reason: "合成说明"}
	svc, err := v.platform.PersonnelRecognition(v.ctx, service.LocalRecognition{})
	ensure(t, err)
	_, err = svc.Review(v.ctx, j, d)
	ensure(t, err)
	v.checkCommand(t, j, d)
	// 重新建服务模拟上一响应丢失，规范化后意义不变。
	svc, err = v.platform.PersonnelRecognition(v.ctx, service.LocalRecognition{})
	ensure(t, err)
	d.Reason = "  合成说明  "
	got, err := svc.Review(v.ctx, j, d)
	ensure(t, err)
	if got.PhotoVersion != j.PhotoVersion || got.Choice != "RETURN" {
		t.Fatal("未返回原受理")
	}
	d.Reason = "合成说明"
	v.checkCommand(t, j, d)
}

// checkCommand 说明同核验命令，照片来源不改，事件不含明文。
func (v *verification22) checkCommand(t *testing.T, j per.PhotoRequest, d per.PhotoReview) {
	t.Helper()
	db, ctx := v.db.Client, v.ctx
	row := db.HcmPerReview.Query().Where(hcmperreview.Kind("FIELD")).OnlyX(ctx)
	photo := db.HcmPerSecret.GetX(ctx, v.file.Secret)
	source := db.HcmCommand.GetX(ctx, *photo.CommandID)
	if row.CommandID == source.ID || row.SourceKey == nil || *row.SourceKey != fmt.Sprintf("ASSET/%d/%d", j.Asset, j.Edition) {
		t.Fatal("核验借用上传命令或丢失照片来源")
	}
	cmd := db.HcmCommand.Query().Where(hcmcommand.RequestKey(d.RequestKey)).OnlyX(ctx)
	reason := db.HcmPerSecret.GetX(ctx, *row.ReasonRef)
	// 仅有同一份本次核验和事件。
	binding := db.HcmPersonBinding.GetX(ctx, row.BindingID)
	actor := fmt.Sprintf("u:%d:m:%d:b:%d", binding.UserID, row.MemberID, row.BindingID)
	if cmd.ActorKey != actor || cmd.ID != row.CommandID || cmd.ActorKey == source.ActorKey || cmd.ActionCode != "PER_PHOTO_REVIEW" ||
		len(cmd.RequestDigest) != 64 || cmd.ResultRef == "" || reason.CommandID == nil || *reason.CommandID != cmd.ID {
		t.Fatal("核验身份、命令、摘要或说明归属不正确")
	}
	v.checkEvent(t, cmd, row, d)
}

// checkEvent 同一受理只对应一个变更事件，说明只能在密封资料中保留。
func (v *verification22) checkEvent(t *testing.T, cmd *ent.HcmCommand, row *ent.HcmPerReview, d per.PhotoReview) {
	t.Helper()
	db, ctx := v.db.Client, v.ctx
	e := db.HcmEvent.Query().Where(hcmevent.CommandID(cmd.ID)).OnlyX(ctx)
	change := db.HcmPerChange.Query().Where(hcmperchange.CommandID(cmd.ID)).OnlyX(ctx)
	if change.EventID != e.ID || change.ObjectID != row.ID || e.TraceID != cmd.TraceID || e.ActorKey != cmd.ActorKey || bytes.Contains(e.Details, []byte(d.Reason)) {
		t.Fatal("核验事件与办理不符或泄漏说明")
	}
}
