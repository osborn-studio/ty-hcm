// 本人入口通过正式 HTTP 办理，数据库仅核对落账结果。
package server_test

import (
	"bytes"
	"fmt"
	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmcommand"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperchange"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperviewlog"
	"testing"
)

// TestPER0035FeedbackHTTP 缺项提示、不合规则的证件号和查阅留痕均由真实本人请求触发。
func TestPER0035FeedbackHTTP(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{})
	v, f := x.selfOpen0035(t, x.register0037(t))
	t.Run("missing", func(t *testing.T) { v.missing0035(t, f, "bank.photo", "identity.photo", "name") })
	t.Run("document", func(t *testing.T) {
		body := v.selfBody0037(t, map[string]string{"identity.kind": "PASSPORT", "identity.number": "X0000***1"})
		require.Contains(t, f.call(t, "my-entry/save", body, 400)["message"], "证件类型")
	})
	// 本人保存同一请求两次后，仍只应有一次变更。
	body := v.selfBody0037(t, x.person.details0037())
	f.call(t, "my-entry/save", body, 200)
	f.call(t, "my-entry/save", body, 200)
	t.Run("audit", func(t *testing.T) { v.auditSelf0035(t, f, body) })
	v.selfPhoto0037(t, f, "ID_FRONT")
	t.Run("back", func(t *testing.T) { v.missing0035(t, f, "identity.back", "bank.photo") })
	t.Run("pdf", func(t *testing.T) { v.photoPDF0035(t, f) })
}

// missing0035 按白名单指出缺项，不暴露卡证号码。
func (v *intake0035) missing0035(t *testing.T, f *fixture, keys ...string) {
	t.Helper()
	body := v.selfBody0037(t, nil)
	body["truth"] = true
	msg := f.call(t, "my-entry/declare", body, 400)["message"]
	for _, key := range keys {
		require.Contains(t, msg, key)
	}
}

// auditSelf0035 同一命令重试不重复写账，本人读值有独立用途记录。
func (v *intake0035) auditSelf0035(t *testing.T, f *fixture, body object) {
	t.Helper()
	view := v.selfRead0037(t, f)
	logs := v.db.Client.HcmPerViewLog.Query().Where(hcmperviewlog.CaseID(v.d.CaseID), hcmperviewlog.Purpose("ENTRY_SELF"), hcmperviewlog.Phase("GRANTED")).AllX(v.ctx)
	require.GreaterOrEqual(t, len(logs), 5)
	for _, key := range []string{"identity.number", "bank.number"} {
		require.NotContains(t, fmt.Sprint(logs), view["values"].(object)[key])
	}
	cmd := v.db.Client.HcmCommand.Query().Where(hcmcommand.RequestKey(body["requestId"].(string))).OnlyX(v.ctx)
	event := v.db.Client.HcmEvent.Query().Where(hcmevent.CommandID(cmd.ID)).OnlyX(v.ctx)
	require.NotNil(t, event.NewVersion)
	require.Equal(t, v.d.Version, *event.NewVersion)
	require.Equal(t, 1, v.db.Client.HcmPerChange.Query().Where(hcmperchange.CommandID(cmd.ID), hcmperchange.EventID(event.ID)).CountX(v.ctx))
}

// photoPDF0035 文件通过正式上传验真，不靠修改文件后缀。
func (v *intake0035) photoPDF0035(t *testing.T, f *fixture) {
	t.Helper()
	raw := selfPDF0035()
	base := v.selfPhotoBase0035(t, "BANK_CARD", raw)
	base["extension"] = "pdf"
	f.call(t, "my-entry/photo", selfPhase0037(base, "BEGIN"), 200)
	selfPhotoParts0037(t, f, base, raw)
	f.call(t, "my-entry/photo", selfPhase0037(base, "ATTACH"), 200)
}

// selfPDF0035 使用材料契约的单页合成 PDF。
func selfPDF0035() []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := []int{}
	for i, body := range []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>", "<< /Type /Page /Parent 2 0 R /Resources << >> /MediaBox [0 0 200 200] >>"} {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	// 目录指向首个对象，交叉索引指向三个实际对象。
	start := b.Len()
	b.WriteString("xref\n0 4\n0000000000 65535 f \n")
	for _, n := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", n)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size 4 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", start)
	return b.Bytes()
}
