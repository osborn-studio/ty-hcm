// 正式归单后由服务端本机任务识别，结果写回持久提示并随照片版本失效。
package server_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperrecognition"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/service"
	"go-wind-admin/pkg/entgo/viewer"
)

// refuseHTTP22 阻断并记录任何外发 HTTP 尝试，不保存请求内容。
type refuseHTTP22 struct {
	calls atomic.Int32 // 仅计尝试次数
}

// RoundTrip 不建立外部连接。
func (g *refuseHTTP22) RoundTrip(*http.Request) (*http.Response, error) {
	g.calls.Add(1)
	return nil, errors.New("识别不得外发")
}

// syntheticRecognition22 在同一私有套接字协议上提供合成读数、失败和超时。
type syntheticRecognition22 struct {
	dir       string            // 私有目录
	listener  *net.UnixListener // 本机监听
	mu        sync.Mutex        // 保护应答和模式
	replies   map[byte]string   // 各字段固定应答
	mode      string            // reply、fail 或 timeout
	release   chan struct{}     // 超时放行
	stopOnce  sync.Once         // 只关闭一次
	active    atomic.Int32      // 正在处理的连接数
	peak      atomic.Int32      // 最大并发连接数
	conns     atomic.Int32      // 累计接收连接数
	acceptEnd chan struct{}     // 接受循环退出
	handlers  sync.WaitGroup    // 在途连接
}

// startSyntheticRecognition22 创建符合服务本机私有目录和套接字要求的替身进程端点。
func startSyntheticRecognition22(t *testing.T, replies map[byte]string) *syntheticRecognition22 {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "r22bg")
	require.NoError(t, err)
	require.NoError(t, os.Chmod(dir, 0o700))
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "reader.sock"), Net: "unix"})
	require.NoError(t, err)
	s := &syntheticRecognition22{dir: dir, listener: l, replies: replies, mode: "reply",
		release: make(chan struct{}), acceptEnd: make(chan struct{})}
	go s.accept()
	t.Cleanup(func() {
		s.stop()
		_ = os.RemoveAll(dir)
	})
	return s
}

// accept 逐个接受本机连接，不解析业务上下文。
func (s *syntheticRecognition22) accept() {
	defer close(s.acceptEnd)
	for {
		c, err := s.listener.AcceptUnix()
		if err != nil {
			return
		}
		s.handlers.Add(1)
		go func() {
			defer s.handlers.Done()
			s.handle(c)
		}()
	}
}

// handle 只按字段码和固定帧长回传合成读数或按模式失败、阻塞。
func (s *syntheticRecognition22) handle(c *net.UnixConn) {
	defer func() { _ = c.Close() }()
	cur := s.active.Add(1)
	defer s.active.Add(-1)
	raisePeak22(&s.peak, cur)
	var head [5]byte
	if _, err := io.ReadFull(c, head[:]); err != nil {
		return
	}
	size := binary.BigEndian.Uint32(head[1:])
	if size == 0 || size > 20<<20 {
		return
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(c, body); err != nil {
		clear(body)
		return
	}
	clear(body)
	s.conns.Add(1)
	s.mu.Lock()
	mode, reply := s.mode, s.replies[head[0]]
	s.mu.Unlock()
	switch mode {
	case "fail":
		return
	case "timeout":
		<-s.release
		return
	}
	// 短暂停留便于并发限制测试观察到同时识别的峰值。
	time.Sleep(2 * time.Millisecond)
	if reply == "" {
		reply = "?"
	}
	_, _ = io.WriteString(c, reply)
}

// raisePeak22 原子记录并发峰值。
func raisePeak22(peak *atomic.Int32, value int32) {
	for {
		old := peak.Load()
		if old >= value || peak.CompareAndSwap(old, value) {
			return
		}
	}
}

// setReply 只调整后续连接的合成应答。
func (s *syntheticRecognition22) setReply(code byte, reply string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.replies[code] = reply
}

// setMode 切换成功、失败或超时。
func (s *syntheticRecognition22) setMode(mode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mode = mode
}

// stop 先放行阻塞连接，再等待监听和在途连接全部退出。
func (s *syntheticRecognition22) stop() {
	s.stopOnce.Do(func() {
		close(s.release)
		_ = s.listener.Close()
		<-s.acceptEnd
		s.handlers.Wait()
	})
}

// normalReplies22 与 form0035 的合成填写内容对应。
func normalReplies22() map[byte]string {
	return map[byte]string{'N': "=合成姓名", 'I': "=99000020000229001X", 'T': "=居民身份证", 'D': "=长期",
		'B': "=合成银行", 'C': "=0000 1234 5678", 'H': "=合成姓名"}
}

// allPhotoFields22 七个逐项核验字段。
func allPhotoFields22() []per.PhotoField {
	return []per.PhotoField{per.IDName, per.IDType, per.IDNumber, per.IDExpiry, per.CardBank, per.CardNumber, per.CardHolder}
}

// wantHint22 合成银行卡号未通过 Luhn 质量校验时只提示看不清，其余按当前值比对。
func wantHint22(field per.PhotoField) per.PhotoResult {
	switch field {
	case per.IDExpiry:
		return per.CurrentID
	case per.CardNumber:
		return per.Obscured
	default:
		return per.Same
	}
}

// currentJob22 按原单当前资料版本生成服务端任务定位。
func currentJob22(t *testing.T, d *ent.HcmPerDocket, field per.PhotoField, engine string) per.PhotoRequest {
	t.Helper()
	j, err := data.CurrentPhoto(d, field, d.EffectiveOn.Format(time.DateOnly), engine)
	ensure(t, err)
	return j
}

// sealInPlace22 在本人当前填写步调用真实入口封存比对依据，供归单后后台识别读取。
func sealInPlace22(t *testing.T, v *intake0035, q data.EntryCapture) {
	t.Helper()
	ctx := v.ctx
	err := roles.AttemptTransaction(ctx, v.db.Client, func(tx *ent.Tx) error {
		doc, err := v.self.Page.Lock(ctx, tx, v.self.Actor)
		if err != nil {
			return err
		}
		raw, err := q.Seal(ctx, tx, doc)
		if err != nil {
			return err
		}
		v.d, err = tx.HcmPerDocket.UpdateOne(doc).SetForm(raw).AddVersion(1).Save(ctx)
		return err
	}).Err
	ensure(t, err)
	v.self.Page.Version = v.d.Version
}

// replaceProof22 只替换证件原件引用，保留同一张银行卡和已核准填写值。
func replaceProof22(t *testing.T, v *intake0035, q data.EntryCapture, proof per.Original) data.EntryCapture {
	t.Helper()
	q.Command = v.command(t, "PER_ENTRY_SUBMIT")
	q.Form.Proof.Files = []per.Original{proof}
	return q
}

// formalEntry22 完成正式发单、本人填写和七项比对引用封存，材料与归单均为真实链路。
func formalEntry22(t *testing.T) *intake0035 {
	t.Helper()
	v := start0035(t)
	q := v.form0035(t)
	ensure(t, v.capture0035(q))
	return v
}

// TestPER0022BackgroundFlow 归单后后台按当前照片版和字段摘要识别，七项提示持久可读且同版不重复。
func TestPER0022BackgroundFlow(t *testing.T) {
	v := formalEntry22(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	if v.db.Client.HcmPerRecognition.Query().CountX(ctx) != 0 {
		t.Fatal("归单同步生成了识别记录")
	}
	sock := startSyntheticRecognition22(t, normalReplies22())
	cfg := service.PaddleOCR(sock.dir, true)
	worker := service.NewRecognitionWorker(v.db.Client, v.platform.Materials, cfg, time.Minute)
	guard := &refuseHTTP22{}
	oldTransport := http.DefaultTransport
	http.DefaultTransport = guard
	defer func() { http.DefaultTransport = oldTransport }()
	var logs bytes.Buffer
	oldLog := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(oldLog)
	n, err := worker.Round(ctx, time.Now().UTC())
	ensure(t, err)
	require.Equal(t, 7, n)
	require.Zero(t, guard.calls.Load())
	require.Equal(t, int32(1), sock.peak.Load(), "默认识别并发上限应为 1")
	require.Zero(t, v.db.Client.HcmPerReview.Query().CountX(ctx), "识别不得自动形成人工结论")
	rows := v.db.Client.HcmPerRecognition.Query().Order(ent.Asc(hcmperrecognition.FieldID)).AllX(ctx)
	require.Len(t, rows, 7)
	for _, row := range rows {
		require.Equal(t, "DONE", row.State)
		require.NotNil(t, row.ResultSecretID)
		require.NotNil(t, row.Verdict)
		require.Equal(t, string(wantHint22(per.PhotoField(row.FieldCode))), *row.Verdict)
		require.Nil(t, row.LeaseUntil)
	}
	hrCtx := identity22(t, v.reader)
	repo, err := v.platform.PersonnelRecognitionRepo(hrCtx, cfg.Version)
	ensure(t, err)
	for _, field := range allPhotoFields22() {
		j := currentJob22(t, v.d, field, cfg.Version)
		hint, err := repo.CurrentHint(hrCtx, j)
		ensure(t, err)
		require.Equal(t, wantHint22(field), hint.Result, field)
		require.NotEmpty(t, hint.Instruction())
	}
	// 合成姓名、证件号、卡号、开户行和照片不得进入日志。
	text := logs.String()
	for _, secret := range []string{"合成姓名", "99000020000229001X", "000012345678", "合成银行"} {
		require.NotContains(t, text, secret)
	}
	conns := sock.conns.Load()
	n, err = worker.Round(ctx, time.Now().UTC())
	ensure(t, err)
	require.Zero(t, n)
	require.Equal(t, conns, sock.conns.Load(), "同一照片版重复识别")
	require.Equal(t, 7, v.db.Client.HcmPerRecognition.Query().CountX(ctx))
}

// TestPER0022BackgroundReplace 换照片后旧提示不再读回，迟到结果不能写入新版本。
func TestPER0022BackgroundReplace(t *testing.T) {
	v := start0035(t)
	form := v.form0035(t)
	sealInPlace22(t, v, form)
	ctx := viewer.NewSystemViewerContext(t.Context())
	sock := startSyntheticRecognition22(t, normalReplies22())
	cfg := service.PaddleOCR(sock.dir, true)
	worker := service.NewRecognitionWorker(v.db.Client, v.platform.Materials, cfg, time.Minute)
	readRepo := data.BackgroundRecognition(v.platform.Materials(1), cfg.Version, time.Minute)
	idFields := []per.PhotoField{per.IDName, per.IDType, per.IDNumber, per.IDExpiry}
	n, err := worker.Round(ctx, time.Now().UTC())
	ensure(t, err)
	require.Equal(t, len(allPhotoFields22()), n)
	old := map[per.PhotoField]per.PhotoRequest{}
	for _, field := range idFields {
		j := currentJob22(t, v.d, field, cfg.Version)
		old[field] = j
		hint, err := readRepo.CurrentHint(ctx, j)
		ensure(t, err)
		require.Equal(t, wantHint22(field), hint.Result, field)
	}
	// 换照片并重新封存后旧任务已非当前版，新版本尚未识别，不回显旧提示。
	newFile := v.attach0035(t, "ID_BOTH", 2)
	sealInPlace22(t, v, replaceProof22(t, v, form, newFile))
	current := map[per.PhotoField]per.PhotoRequest{}
	for _, field := range idFields {
		j := currentJob22(t, v.d, field, cfg.Version)
		current[field] = j
		require.NotEqual(t, old[field].PhotoVersion, j.PhotoVersion)
		_, err := readRepo.CurrentHint(ctx, old[field])
		require.Error(t, err)
		hint, err := readRepo.CurrentHint(ctx, j)
		ensure(t, err)
		require.Equal(t, per.NoReading, hint.Result)
	}
	// 已领取的旧结果在换图后写入必须被拒绝，不产生新密文读数。
	lease, err := readRepo.Claim(ctx, current[per.IDExpiry])
	ensure(t, err)
	raw, err := readRepo.Photo(ctx, lease)
	ensure(t, err)
	clear(raw)
	third := v.attach0035(t, "ID_BOTH", 3)
	sealInPlace22(t, v, replaceProof22(t, v, form, third))
	if _, err = readRepo.Finish(ctx, lease, per.Observation{Text: "2020-01-01"}); err == nil {
		t.Fatal("换图后迟到结果覆盖新版本")
	}
	for _, field := range idFields {
		j := currentJob22(t, v.d, field, cfg.Version)
		hint, err := readRepo.CurrentHint(ctx, j)
		ensure(t, err)
		require.Equal(t, per.NoReading, hint.Result)
	}
	sock.setReply('D', "=2020-01-01")
	sock.setReply('T', "=居民身份证")
	n, err = worker.Round(ctx, time.Now().UTC())
	ensure(t, err)
	require.Equal(t, len(allPhotoFields22()), n)
	for _, field := range idFields {
		j := currentJob22(t, v.d, field, cfg.Version)
		hint, err := readRepo.CurrentHint(ctx, j)
		ensure(t, err)
		if field == per.IDExpiry {
			require.Equal(t, per.ExpiredID, hint.Result)
		} else {
			require.Equal(t, wantHint22(field), hint.Result)
		}
	}
}

// TestPER0022BackgroundManual 失败、超时和停用都保留人工核对提示，人工核实仍可提交。
func TestPER0022BackgroundManual(t *testing.T) {
	for _, mode := range []string{"fail", "timeout"} {
		t.Run(mode, func(t *testing.T) {
			v := formalEntry22(t)
			ctx := viewer.NewSystemViewerContext(t.Context())
			sock := startSyntheticRecognition22(t, normalReplies22())
			sock.setMode(mode)
			cfg := service.PaddleOCR(sock.dir, true)
			if mode == "timeout" {
				cfg.Timeout = 30 * time.Millisecond
			}
			worker := service.NewRecognitionWorker(v.db.Client, v.platform.Materials, cfg, time.Minute)
			n, err := worker.Round(ctx, time.Now().UTC())
			ensure(t, err)
			require.Equal(t, 7, n)
			rows := v.db.Client.HcmPerRecognition.Query().AllX(ctx)
			require.Len(t, rows, 7)
			for _, row := range rows {
				require.Equal(t, "MANUAL", row.State)
				require.Nil(t, row.ResultSecretID)
				require.NotNil(t, row.Verdict)
				require.Equal(t, string(per.NoReading), *row.Verdict)
			}
			hrCtx := identity22(t, v.reader)
			repo, err := v.platform.PersonnelRecognitionRepo(hrCtx, cfg.Version)
			ensure(t, err)
			hint, err := repo.CurrentHint(hrCtx, currentJob22(t, v.d, per.IDName, cfg.Version))
			ensure(t, err)
			require.Equal(t, per.NoReading, hint.Result)
			require.Contains(t, hint.Instruction(), "请人工核对")
			svc, err := v.platform.PersonnelRecognition(hrCtx, service.LocalRecognition{})
			ensure(t, err)
			j := currentJob22(t, v.d, per.IDName, "MANUAL")
			_, err = svc.Review(hrCtx, j, per.PhotoReview{RequestKey: "manual-" + mode, Choice: "PASS", Checked: true})
			ensure(t, err)
			require.Equal(t, 1, v.db.Client.HcmPerReview.Query().CountX(ctx))
		})
	}
	t.Run("disabled", func(t *testing.T) {
		v := formalEntry22(t)
		ctx := viewer.NewSystemViewerContext(t.Context())
		t.Setenv("PLAT_PER_OCR_DIR", "")
		t.Setenv("PLAT_PER_OCR_SLOTS", "")
		cfg := service.InstalledRecognition()
		require.False(t, cfg.Enabled)
		worker := service.NewRecognitionWorker(v.db.Client, v.platform.Materials, cfg, time.Minute)
		n, err := worker.Round(ctx, time.Now().UTC())
		ensure(t, err)
		require.Zero(t, n)
		require.Zero(t, v.db.Client.HcmPerRecognition.Query().CountX(ctx))
		hrCtx := identity22(t, v.reader)
		repo, err := v.platform.PersonnelRecognitionRepo(hrCtx, "MANUAL")
		ensure(t, err)
		j := currentJob22(t, v.d, per.IDName, "MANUAL")
		hint, err := repo.CurrentHint(hrCtx, j)
		ensure(t, err)
		require.Equal(t, per.NoReading, hint.Result)
		require.Contains(t, hint.Instruction(), "请人工核对")
		svc, err := v.platform.PersonnelRecognition(hrCtx, cfg)
		ensure(t, err)
		_, err = svc.Review(hrCtx, j, per.PhotoReview{RequestKey: "manual-off", Choice: "PASS", Checked: true})
		ensure(t, err)
	})
}

// TestPER0022BackgroundResume 进程退出留下的过期任务由下一轮接着做，未过期任务不并发重复。
func TestPER0022BackgroundResume(t *testing.T) {
	v := start0035(t)
	sealInPlace22(t, v, v.form0035(t))
	ctx := viewer.NewSystemViewerContext(t.Context())
	sock := startSyntheticRecognition22(t, normalReplies22())
	cfg := service.PaddleOCR(sock.dir, true)
	repo := data.BackgroundRecognition(v.platform.Materials(1), cfg.Version, time.Hour)
	leases := map[per.PhotoField]per.PhotoLease{}
	for _, field := range allPhotoFields22() {
		lease, err := repo.Claim(ctx, currentJob22(t, v.d, field, cfg.Version))
		ensure(t, err)
		leases[field] = lease
	}
	worker := service.NewRecognitionWorker(v.db.Client, v.platform.Materials, cfg, time.Minute)
	n, err := worker.Round(ctx, time.Now().UTC())
	ensure(t, err)
	require.Zero(t, n)
	require.Zero(t, sock.conns.Load())
	// 只让其中一项的领取过期，模拟重启后继续未完成任务。
	_, err = v.db.Client.HcmPerRecognition.UpdateOneID(leases[per.IDType].ID).
		SetLeaseUntil(time.Now().UTC().Add(-time.Minute)).Save(ctx)
	ensure(t, err)
	n, err = worker.Round(ctx, time.Now().UTC())
	ensure(t, err)
	require.Equal(t, 1, n)
	require.Equal(t, len(allPhotoFields22()), v.db.Client.HcmPerRecognition.Query().CountX(ctx))
	row := v.db.Client.HcmPerRecognition.GetX(ctx, leases[per.IDType].ID)
	require.Equal(t, "DONE", row.State)
	require.NotNil(t, row.ResultSecretID)
	require.Nil(t, row.LeaseUntil)
	require.Greater(t, row.Version, leases[per.IDType].Version)
	other := v.db.Client.HcmPerRecognition.GetX(ctx, leases[per.IDExpiry].ID)
	require.Equal(t, "PROCESSING", other.State)
	hint, err := repo.CurrentHint(ctx, currentJob22(t, v.d, per.IDType, cfg.Version))
	ensure(t, err)
	require.Equal(t, per.Same, hint.Result)
}
