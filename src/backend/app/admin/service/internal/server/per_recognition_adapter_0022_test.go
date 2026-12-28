// 在真实选账、登记和资料事务中重放离线合成样本的单项响应。
package server_test

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/service"
)

// TestPER0022Type 离线进程的居民身份证输出按登记码比对，不能判作异常。
func TestPER0022Type(t *testing.T) {
	v := setupVerification22(t)
	j := v.job(t, per.IDType)
	svc := v.reader22(t, 'T', "=居民身份证")
	h, err := svc.Run(v.ctx, j)
	ensure(t, err)
	if h.Result != per.Same || h.Reminder() != "" || h.Instruction() != "身份证人像面（一致）" {
		t.Fatal("居民身份证与登记码不一致")
	}
	// 一致不自动通过，人工核实后不强求异常说明。
	db := v.db.Client
	if db.HcmPerReview.Query().ExistX(v.ctx) {
		t.Fatal("识别自动作出决定")
	}
	itemCall36{t: t, o: v.originals21, item: verifyItemKey37(j.Field), generation: j.Generation, asset: j.Asset, edition: j.Edition, pass: true}.call()
	row := db.HcmPerReview.Query().OnlyX(v.ctx)
	// 识别只作提示，人工结论固定为确认，不写识别读数作结论。
	if row.Verdict == nil || *row.Verdict != "CONFIRMED" || row.ReasonRef != nil {
		t.Fatal("人工核验结论或说明不符合新入口")
	}
}

// reader22 仅向真实适配器开放一次本地测试连接，严格核对字段和合成原图。
func (v *verification22) reader22(t *testing.T, field byte, reply string) *service.RecognitionService {
	t.Helper()
	dir, err := os.MkdirTemp("", "r22")
	ensure(t, err)
	t.Cleanup(func() { ensure(t, os.RemoveAll(dir)) })
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "reader.sock"), Net: "unix"})
	ensure(t, err)
	ensure(t, l.SetDeadline(time.Now().Add(12*time.Second)))
	done := make(chan bool, 1)
	go func() { done <- v.answer22(l, field, reply) }()
	// 先关闭监听，未收到预期原件时不让人工降级掩盖失败。
	t.Cleanup(func() {
		ensure(t, l.Close())
		if !<-done {
			t.Error("适配器未传入当前合成原件")
		}
	})
	svc, err := v.platform.PersonnelRecognition(v.ctx, service.PaddleOCR(dir, true))
	ensure(t, err)
	return svc
}

// answer22 只回传字段结果，不给识别进程传递登记值或业务标识。
func (v *verification22) answer22(l net.Listener, field byte, reply string) bool {
	c, err := l.Accept()
	if err != nil {
		return false
	}
	defer cleanup.Finish(c.Close)
	var head [5]byte
	if c.SetDeadline(time.Now().Add(8*time.Second)) != nil {
		return false
	}
	if _, err = io.ReadFull(c, head[:]); err != nil || head[0] != field || int(binary.BigEndian.Uint32(head[1:])) != len(v.body) {
		return false
	}
	// 不留明文副本。
	raw := make([]byte, len(v.body))
	defer clear(raw)
	if _, err = io.ReadFull(c, raw); err != nil || !bytes.Equal(raw, v.body) {
		return false
	}
	n, err := io.WriteString(c, reply)
	return err == nil && n == len(reply)
}
