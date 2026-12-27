// 正式归单后由服务端本机任务识别，结果写回持久提示并随照片版本失效。
package server_test

import (
	"bytes"
	"context"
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
	"go-wind-admin/app/admin/service/internal/directory"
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
	// 只读固定帧头和一帧合成原图，不解析业务字段。
	code, body, ok := readFrame22(c)
	clear(body)
	if !ok {
		return
	}
	s.conns.Add(1)
	s.answer22(c, code)
}

// readFrame22 只接受五字节帧头和有界原图长度。
func readFrame22(c *net.UnixConn) (byte, []byte, bool) {
	var head [5]byte
	if _, err := io.ReadFull(c, head[:]); err != nil {
		return 0, nil, false
	}
	size := binary.BigEndian.Uint32(head[1:])
	if size == 0 || size > 20<<20 {
		return 0, nil, false
	}
	body := make([]byte, size)
	if _, err := io.ReadFull(c, body); err != nil {
		clear(body)
		return 0, nil, false
	}
	return head[0], body, true
}

// answer22 按当前模式返回合成读数、断开或阻塞至测试放行。
func (s *syntheticRecognition22) answer22(c *net.UnixConn, code byte) {
	s.mu.Lock()
	mode, reply := s.mode, s.replies[code]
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

// idFields22 换照片时会改版的证件字段。
func idFields22() []per.PhotoField {
	return []per.PhotoField{per.IDName, per.IDType, per.IDNumber, per.IDExpiry}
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
		// 只留在当前填写步，模拟已封存但尚未送审的办理稿。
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

// mustRound22 执行一轮后台识别并断言没有扫描或存储错误。
func mustRound22(t *testing.T, worker *service.RecognitionWorker, ctx context.Context) int {
	t.Helper()
	n, err := worker.Round(ctx, time.Now().UTC())
	ensure(t, err)
	return n
}

// blockHTTP22 阻断本轮外部 HTTP 并返回恢复函数。
func blockHTTP22() (*refuseHTTP22, func()) {
	guard := &refuseHTTP22{}
	old := http.DefaultTransport
	http.DefaultTransport = guard
	return guard, func() { http.DefaultTransport = old }
}

// captureLogs22 捕获本轮标准日志并返回恢复函数。
func captureLogs22() (*bytes.Buffer, func()) {
	var logs bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logs)
	return &logs, func() { log.SetOutput(old) }
}

// requireNoSecrets22 合成姓名、证件号、卡号和开户行不得进入日志。
func requireNoSecrets22(t *testing.T, text string) {
	t.Helper()
	for _, secret := range []string{"合成姓名", "99000020000229001X", "000012345678", "合成银行"} {
		require.NotContains(t, text, secret)
	}
}

// flowEnv22 汇总正式识别流程共用的一轮上下文和装配。
type flowEnv22 struct {
	v      *intake0035                // 真实原单与本人会话
	ctx    context.Context            // 系统视图上下文
	sock   *syntheticRecognition22    // 合成本机端点
	cfg    service.LocalRecognition   // 本机识别配置
	worker *service.RecognitionWorker // 后台识别工作器
}

// TestPER0022BackgroundFlow 归单后后台按当前照片版和字段摘要识别，七项提示持久可读且同版不重复。
func TestPER0022BackgroundFlow(t *testing.T) {
	v := formalEntry22(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	require.Zero(t, v.db.Client.HcmPerRecognition.Query().CountX(ctx), "归单同步生成了识别记录")
	sock := startSyntheticRecognition22(t, normalReplies22())
	cfg := service.PaddleOCR(sock.dir, true)
	e := &flowEnv22{v: v, ctx: ctx, sock: sock, cfg: cfg,
		worker: service.NewRecognitionWorker(v.db.Client, v.platform.Materials, cfg, time.Minute)}
	// 本轮识别不得外发、绕过并发上限或自动形成人工结论。
	require.Equal(t, 7, e.round(t))
	assertDoneRows22(t, e.v, e.ctx)
	assertAllHints22(t, e.v, e.cfg)
	e.sameNoRepeat(t)
}

// round 在阻断外发和捕获日志下执行一轮完整识别。
func (e *flowEnv22) round(t *testing.T) int {
	t.Helper()
	guard, restoreHTTP := blockHTTP22()
	defer restoreHTTP()
	logs, restoreLog := captureLogs22()
	defer restoreLog()
	n := mustRound22(t, e.worker, e.ctx)
	// 除日志和网络外，还须确认未自动形成人工结论。
	require.Zero(t, guard.calls.Load())
	require.Equal(t, int32(1), e.sock.peak.Load(), "默认识别并发上限应为 1")
	require.Zero(t, e.v.db.Client.HcmPerReview.Query().CountX(e.ctx), "识别不得自动形成人工结论")
	requireNoSecrets22(t, logs.String())
	return n
}

// sameNoRepeat 同一版本再跑一轮不重复取图、不新增任务或人工结论。
func (e *flowEnv22) sameNoRepeat(t *testing.T) {
	t.Helper()
	conns := e.sock.conns.Load()
	require.Zero(t, mustRound22(t, e.worker, e.ctx))
	require.Equal(t, conns, e.sock.conns.Load(), "同一照片版重复识别")
	require.Equal(t, 7, e.v.db.Client.HcmPerRecognition.Query().CountX(e.ctx))
}

// assertDoneRows22 核对七项均已持久化比对结论和密文读数且租约已释放。
func assertDoneRows22(t *testing.T, v *intake0035, ctx context.Context) {
	t.Helper()
	rows := v.db.Client.HcmPerRecognition.Query().Order(ent.Asc(hcmperrecognition.FieldID)).AllX(ctx)
	require.Len(t, rows, 7)
	for _, row := range rows {
		require.Equal(t, "DONE", row.State)
		require.NotNil(t, row.ResultSecretID)
		require.NotNil(t, row.Verdict)
		require.Equal(t, string(wantHint22(per.PhotoField(row.FieldCode))), *row.Verdict)
		require.Nil(t, row.LeaseUntil)
	}
}

// assertAllHints22 以经办核验身份复用识别仓储回读七项当前提示。
func assertAllHints22(t *testing.T, v *intake0035, cfg service.LocalRecognition) {
	t.Helper()
	hrCtx := identity22(t, v.reader)
	repo, err := v.platform.PersonnelRecognitionRepo(hrCtx, cfg.Version)
	ensure(t, err)
	for _, field := range allPhotoFields22() {
		hint, err := repo.CurrentHint(hrCtx, currentJob22(t, v.d, field, cfg.Version))
		ensure(t, err)
		require.Equal(t, wantHint22(field), hint.Result, field)
		require.NotEmpty(t, hint.Instruction())
	}
}

// replaceEnv22 汇总换版场景共用的真实办理稿、识别端点与后台工作器。
type replaceEnv22 struct {
	v      *intake0035                // 真实原单与本人会话
	form   data.EntryCapture          // 首次封存表单
	ctx    context.Context            // 系统视图上下文
	sock   *syntheticRecognition22    // 合成本机端点
	cfg    service.LocalRecognition   // 本机识别配置
	worker *service.RecognitionWorker // 后台识别工作器
	repo   data.RecognitionRepo       // 回读提示的既有识别仓储
}

// TestPER0022BackgroundReplace 换照片后旧提示不再读回，迟到结果不能写入新版本。
func TestPER0022BackgroundReplace(t *testing.T) {
	v := start0035(t)
	form := v.form0035(t)
	sealInPlace22(t, v, form)
	ctx := viewer.NewSystemViewerContext(t.Context())
	sock := startSyntheticRecognition22(t, normalReplies22())
	cfg := service.PaddleOCR(sock.dir, true)
	e := &replaceEnv22{v: v, form: form, ctx: ctx, sock: sock, cfg: cfg,
		worker: service.NewRecognitionWorker(v.db.Client, v.platform.Materials, cfg, time.Minute),
		repo:   data.BackgroundRecognition(v.platform.Materials(1), cfg.Version, time.Minute, directory.BackgroundRecognitionGuard(v.db.Client, cfg.Version))}
	// 首次封存识别全部七项，并保存证件旧版本。
	require.Equal(t, len(allPhotoFields22()), mustRound22(t, e.worker, e.ctx))
	old := assertInitialReplaceHints22(t, e, cfg.Version)
	// 换照片并重新封存后旧提示不得回显，新版本先保持未识别。
	newFile := v.attach0035(t, "ID_BOTH", 2)
	sealInPlace22(t, v, replaceProof22(t, v, form, newFile))
	current := assertReplacedNoHint22(t, e, cfg.Version, old)
	// 迟到旧结果不得覆盖第三次换版。
	rejectLateResult22(t, e, form, current[per.IDExpiry])
	// 新版本重新识别后只产生新结论，不复活旧提示。
	assertFinalReplaceHints22(t, e, cfg.Version)
}

// assertInitialReplaceHints22 记录首次封存后的证件版本并核对旧提示。
func assertInitialReplaceHints22(t *testing.T, e *replaceEnv22, engine string) map[per.PhotoField]per.PhotoRequest {
	t.Helper()
	old := map[per.PhotoField]per.PhotoRequest{}
	for _, field := range idFields22() {
		j := currentJob22(t, e.v.d, field, engine)
		old[field] = j
		hint, err := e.repo.CurrentHint(e.ctx, j)
		ensure(t, err)
		require.Equal(t, wantHint22(field), hint.Result, field)
	}
	return old
}

// assertReplacedNoHint22 核对旧任务不可回读且换版后新任务尚无旧结论。
func assertReplacedNoHint22(t *testing.T, e *replaceEnv22, engine string, old map[per.PhotoField]per.PhotoRequest) map[per.PhotoField]per.PhotoRequest {
	t.Helper()
	current := map[per.PhotoField]per.PhotoRequest{}
	for _, field := range idFields22() {
		j := currentJob22(t, e.v.d, field, engine)
		current[field] = j
		require.NotEqual(t, old[field].PhotoVersion, j.PhotoVersion)
		// 旧任务定位已不是当前版本，不得返回旧提示。
		_, err := e.repo.CurrentHint(e.ctx, old[field])
		require.Error(t, err)
		hint, err := e.repo.CurrentHint(e.ctx, j)
		ensure(t, err)
		require.Equal(t, per.NoReading, hint.Result)
	}
	return current
}

// rejectLateResult22 在领取旧版结果后再次换图，迟到写回必须被拒绝。
func rejectLateResult22(t *testing.T, e *replaceEnv22, form data.EntryCapture, job per.PhotoRequest) {
	t.Helper()
	lease, err := e.repo.Claim(e.ctx, job)
	ensure(t, err)
	raw, err := e.repo.Photo(e.ctx, lease)
	ensure(t, err)
	clear(raw)
	// 第三次换版并重新封存后旧领取不能写入。
	third := e.v.attach0035(t, "ID_BOTH", 3)
	sealInPlace22(t, e.v, replaceProof22(t, e.v, form, third))
	if _, err = e.repo.Finish(e.ctx, lease, per.Observation{Text: "2020-01-01"}); err == nil {
		t.Fatal("换图后迟到结果覆盖新版本")
	}
	for _, field := range idFields22() {
		hint, err := e.repo.CurrentHint(e.ctx, currentJob22(t, e.v.d, field, e.cfg.Version))
		ensure(t, err)
		require.Equal(t, per.NoReading, hint.Result)
	}
}

// assertFinalReplaceHints22 让新版本重新识别并核对新结论替换旧提示。
func assertFinalReplaceHints22(t *testing.T, e *replaceEnv22, engine string) {
	t.Helper()
	e.sock.setReply('D', "=2020-01-01")
	e.sock.setReply('T', "=居民身份证")
	require.Equal(t, len(allPhotoFields22()), mustRound22(t, e.worker, e.ctx))
	for _, field := range idFields22() {
		hint, err := e.repo.CurrentHint(e.ctx, currentJob22(t, e.v.d, field, engine))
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
		t.Run(mode, func(t *testing.T) { checkManualFallback22(t, mode) })
	}
	t.Run("disabled", checkDisabledFallback22)
}

// checkManualFallback22 验证失败或超时后逐项转人工且人工核实可提交。
func checkManualFallback22(t *testing.T, mode string) {
	v := formalEntry22(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	sock := startSyntheticRecognition22(t, normalReplies22())
	sock.setMode(mode)
	cfg := service.PaddleOCR(sock.dir, true)
	if mode == "timeout" {
		cfg.Timeout = 30 * time.Millisecond
	}
	worker := service.NewRecognitionWorker(v.db.Client, v.platform.Materials, cfg, time.Minute)
	// 七个字段逐项转人工，不保留任何自动读数。
	require.Equal(t, 7, mustRound22(t, worker, ctx))
	assertManualRows22(t, v, ctx)
	hrCtx := identity22(t, v.reader)
	repo, err := v.platform.PersonnelRecognitionRepo(hrCtx, cfg.Version)
	ensure(t, err)
	assertManualHint22(t, manualRead22{repo: repo, ctx: hrCtx, v: v, engine: cfg.Version})
	reviewManual22(t, v, hrCtx, "manual-"+mode)
}

// checkDisabledFallback22 未部署时后台不取图，页面仍回读人工提示并允许人工核实。
func checkDisabledFallback22(t *testing.T) {
	v := formalEntry22(t)
	ctx := viewer.NewSystemViewerContext(t.Context())
	t.Setenv("PLAT_PER_OCR_DIR", "")
	t.Setenv("PLAT_PER_OCR_SLOTS", "")
	cfg := service.InstalledRecognition()
	require.False(t, cfg.Enabled)
	worker := service.NewRecognitionWorker(v.db.Client, v.platform.Materials, cfg, time.Minute)
	require.Zero(t, mustRound22(t, worker, ctx))
	require.Zero(t, v.db.Client.HcmPerRecognition.Query().CountX(ctx))
	hrCtx := identity22(t, v.reader)
	repo, err := v.platform.PersonnelRecognitionRepo(hrCtx, "MANUAL")
	ensure(t, err)
	assertManualHint22(t, manualRead22{repo: repo, ctx: hrCtx, v: v, engine: "MANUAL"})
	reviewManual22(t, v, hrCtx, "manual-off")
}

// assertManualRows22 核对七个字段均转人工且不产生密文读数。
func assertManualRows22(t *testing.T, v *intake0035, ctx context.Context) {
	t.Helper()
	rows := v.db.Client.HcmPerRecognition.Query().AllX(ctx)
	require.Len(t, rows, 7)
	for _, row := range rows {
		require.Equal(t, "MANUAL", row.State)
		require.Nil(t, row.ResultSecretID)
		require.NotNil(t, row.Verdict)
		require.Equal(t, string(per.NoReading), *row.Verdict)
	}
}

// manualRead22 人工核对提示回读所需的当前仓储、身份和版本。
type manualRead22 struct {
	repo   data.RecognitionRepo // 当前企业识别仓储
	ctx    context.Context      // 核验人上下文
	v      *intake0035          // 当前真实原单
	engine string               // 当前引擎版本
}

// assertManualHint22 回读当前人工核对提示，必须明确给出对照材料。
func assertManualHint22(t *testing.T, m manualRead22) {
	t.Helper()
	hint, err := m.repo.CurrentHint(m.ctx, currentJob22(t, m.v.d, per.IDName, m.engine))
	ensure(t, err)
	require.Equal(t, per.NoReading, hint.Result)
	require.Contains(t, hint.Instruction(), "请人工核对")
}

// reviewManual22 以正式核验服务完成一项人工结论，识别停用或失败不得阻拦。
func reviewManual22(t *testing.T, v *intake0035, hrCtx context.Context, requestKey string) {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	svc, err := v.platform.PersonnelRecognition(hrCtx, service.LocalRecognition{})
	ensure(t, err)
	j := currentJob22(t, v.d, per.IDName, "MANUAL")
	_, err = svc.Review(hrCtx, j, per.PhotoReview{RequestKey: requestKey, Choice: "PASS", Checked: true})
	ensure(t, err)
	require.Equal(t, 1, v.db.Client.HcmPerReview.Query().CountX(ctx))
}

// resumeEnv22 汇总恢复场景共用的真实原单、领取记录和工作器。
type resumeEnv22 struct {
	v      *intake0035                       // 真实原单与本人会话
	ctx    context.Context                   // 系统视图上下文
	sock   *syntheticRecognition22           // 合成本机端点
	cfg    service.LocalRecognition          // 本机识别配置
	repo   data.RecognitionRepo              // 后台识别仓储
	worker *service.RecognitionWorker        // 后台识别工作器
	leases map[per.PhotoField]per.PhotoLease // 已领取的各字段任务
}

// TestPER0022BackgroundResume 进程退出留下的过期任务由下一轮接着做，未过期任务不并发重复。
func TestPER0022BackgroundResume(t *testing.T) {
	v := start0035(t)
	sealInPlace22(t, v, v.form0035(t))
	ctx := viewer.NewSystemViewerContext(t.Context())
	sock := startSyntheticRecognition22(t, normalReplies22())
	cfg := service.PaddleOCR(sock.dir, true)
	e := &resumeEnv22{v: v, ctx: ctx, sock: sock, cfg: cfg,
		repo:   data.BackgroundRecognition(v.platform.Materials(1), cfg.Version, time.Hour, directory.BackgroundRecognitionGuard(v.db.Client, cfg.Version)),
		worker: service.NewRecognitionWorker(v.db.Client, v.platform.Materials, cfg, time.Minute)}
	e.leases = e.claimAll(t)
	require.Zero(t, mustRound22(t, e.worker, e.ctx))
	require.Zero(t, sock.conns.Load())
	// 只让其中一项的领取过期，模拟重启后继续未完成任务。
	e.expireLease(t, per.IDType)
	require.Equal(t, 1, mustRound22(t, e.worker, e.ctx))
	e.assertResumed(t)
}

// claimAll 先由后台仓储领取全部当前任务，制造进程中断前状态。
func (e *resumeEnv22) claimAll(t *testing.T) map[per.PhotoField]per.PhotoLease {
	t.Helper()
	leases := map[per.PhotoField]per.PhotoLease{}
	for _, field := range allPhotoFields22() {
		lease, err := e.repo.Claim(e.ctx, currentJob22(t, e.v.d, field, e.cfg.Version))
		ensure(t, err)
		leases[field] = lease
	}
	return leases
}

// expireLease 将已领取任务的租约置为过期。
func (e *resumeEnv22) expireLease(t *testing.T, field per.PhotoField) {
	t.Helper()
	_, err := e.v.db.Client.HcmPerRecognition.UpdateOneID(e.leases[field].ID).
		SetLeaseUntil(time.Now().UTC().Add(-time.Minute)).Save(e.ctx)
	ensure(t, err)
}

// assertResumed 核对过期任务沿用原领取行续做，未过期任务保持原状。
func (e *resumeEnv22) assertResumed(t *testing.T) {
	t.Helper()
	require.Equal(t, len(allPhotoFields22()), e.v.db.Client.HcmPerRecognition.Query().CountX(e.ctx))
	row := e.v.db.Client.HcmPerRecognition.GetX(e.ctx, e.leases[per.IDType].ID)
	require.Equal(t, "DONE", row.State)
	require.NotNil(t, row.ResultSecretID)
	require.Nil(t, row.LeaseUntil)
	require.Greater(t, row.Version, e.leases[per.IDType].Version)
	other := e.v.db.Client.HcmPerRecognition.GetX(e.ctx, e.leases[per.IDExpiry].ID)
	require.Equal(t, "PROCESSING", other.State)
	hint, err := e.repo.CurrentHint(e.ctx, currentJob22(t, e.v.d, per.IDType, e.cfg.Version))
	ensure(t, err)
	require.Equal(t, per.Same, hint.Result)
}
