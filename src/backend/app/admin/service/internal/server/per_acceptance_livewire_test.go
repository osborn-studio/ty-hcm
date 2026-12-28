//go:build perlive && (linux || darwin)

// 本文件把原有测试处理器替换为本轮真实回环服务。
package server_test

import (
	"crypto/sha256"
	"fmt"
	"hash"
	"io"
	// 网络与进程组件只转发到本轮隔离监听器。
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"go-wind-admin/app/admin/service/internal/cleanup"
)

// perLabMaterialKeys 是允许传入子进程并随测试改向的合成材料白名单。
var perLabMaterialKeys = []string{
	"PLAT_VERIFIED_PEOPLE_FILE", "PLAT_SCOPE_CATALOG_FILE", "PLAT_BOOK_APPROVAL_FILE",
	"PLAT_ACCESS_CASE_FILE", "PLAT_FLOW_SOURCE_FILE", "PLAT_RECOVERY_APPROVAL_FILE",
	"PLAT_ROLE_TEMPLATE_FILE", "PLAT_ORG_APPROVAL_FILE", "PLAT_PER_MATERIAL_DIR", "PLAT_PER_SOURCE_DIR",
}

// perLabRegistry 让夹具副本也能找到同一数据库对应的真实服务。
var perLabRegistry sync.Map

// perLabService 只持有本轮进程、固定材料链接和无代理传输状态。
type perLabService struct {
	synthetic string            // 实服核验时由测试即时生成的合成用途登记
	fixture   *fixture          // 原夹具提供既有密钥和登录材料
	root      string            // 本轮固定私有链接目录
	addr      string            // 已核准的回环监听地址
	client    *http.Transport   // 支持并发且不设置响应头超时
	cmd       *exec.Cmd         // 本轮独立进程组的启动进程
	t         *testing.T        // 仅记录摘要和装配错误
	mu        sync.Mutex        // 串行更新固定链接，避免并发请求看到中间态
	links     map[string]string // 各白名单变量当前指向的测试原件
}

// perLabWire 沿用原联验连接，可另给一份本次合成用途目录，不继承同名系统环境变量。
func perLabWire(t *testing.T, f *fixture, synthetic ...string) {
	t.Helper()
	lab := &perLabService{fixture: f, root: t.TempDir(), addr: perLabAddress(t), t: t, links: map[string]string{}}
	if len(synthetic) > 1 {
		t.Fatal("不得混用多份合成用途登记")
	}
	if len(synthetic) == 1 {
		lab.synthetic = synthetic[0]
	}
	lab.client = &http.Transport{Proxy: nil, MaxIdleConns: 100, MaxIdleConnsPerHost: 64}
	perLabRegistry.Store(f.db, lab)
	t.Cleanup(func() {
		// 条件删除只移除本实例，停止操作可安全重复执行。
		perLabRegistry.CompareAndDelete(f.db, lab)
		lab.stop(t)
		// 独立程序退出后复核原端口已释放。
		if lab.synthetic != "" {
			perRestorePortClosed(t, lab)
		}
	})
	lab.start(t)
	f.http = lab
}

// perLabRestart 真实停止并重启原进程组，再按原登录材料取得新会话。
func perLabRestart(t *testing.T, f *fixture) {
	t.Helper()
	value, ok := perLabRegistry.Load(f.db)
	if !ok {
		t.Fatal("当前夹具未接入人员独立服务")
	}
	lab := value.(*perLabService)
	lab.stop(t)
	lab.start(t)
	f.http = lab
	perLabReloginAdmin(t, lab, f)
	f.token = perLoginHTTP(t, f, f.login).token
}

// perLabReloginAdmin 在经办人重启时单独恢复主管理员，并拒绝其旧令牌。
func perLabReloginAdmin(t *testing.T, lab *perLabService, current *fixture) {
	t.Helper()
	admin := lab.fixture
	// 主夹具自身重启由原有重登负责，空令牌无需额外建立会话。
	if admin == current || admin.token == "" {
		return
	}
	// 使用夹具副本核验旧管理员令牌，避免覆盖后吞掉误用。
	stale := *admin
	stale.call(t, "me", nil, 401)
	// 主管理员使用自身登录材料独立重登，不复用经办人会话。
	admin.token = perLoginHTTP(t, admin, admin.login).token
	if admin.call(t, "me", nil, 200)["username"] != "operator" {
		t.Fatal("主管理员重登后的本人身份不是 operator")
	}
}

// ServeHTTP 同步材料链接后通过真实回环连接转发，不构造业务响应。
func (l *perLabService) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !perLabValidRequest(w, r) {
		return
	}
	if !l.materialsReady(w) {
		return
	}
	// 材料同步后才创建转发请求并访问真实进程。
	req, requestBody := perLabRequest(r, l.addr)
	resp, err := l.client.RoundTrip(req)
	if err != nil {
		l.t.Errorf("真实回环请求失败：%v", err)
		http.Error(w, "回环服务不可用", http.StatusBadGateway)
		return
	}
	defer cleanup.Finish(resp.Body.Close)
	l.writeResponse(w, r, resp, requestBody)
}

// materialsReady 每次请求前反映最新 t.Setenv，不修改样本原件。
func (l *perLabService) materialsReady(w http.ResponseWriter) bool {
	if err := l.syncMaterials(); err != nil {
		l.t.Errorf("同步本轮材料链接失败：%v", err)
		http.Error(w, "材料链接不可用", http.StatusInternalServerError)
		return false
	}
	return true
}

// perLabValidRequest 只接受现有夹具生成的本地管理 API 相对路径。
func perLabValidRequest(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.IsAbs() || r.URL.Host != "" || !strings.HasPrefix(r.URL.Path, "/admin/v1/") {
		http.Error(w, "拒绝非本地管理请求", http.StatusBadRequest)
		return false
	}
	return true
}

// perLabRequest 复制原请求头和上下文，并流式计算请求正文摘要。
func perLabRequest(r *http.Request, addr string) (*http.Request, *perLabHashBody) {
	req := r.Clone(r.Context())
	req.URL.Scheme, req.URL.Host, req.RequestURI = "http", addr, ""
	req.Host = addr
	source := req.Body
	if source == nil {
		source = http.NoBody
	}
	body := &perLabHashBody{ReadCloser: source, digest: sha256.New()}
	req.Body = body
	return req, body
}

// perLabHashBody 在传输时统计正文，不缓存可能较大的导入文件。
type perLabHashBody struct {
	io.ReadCloser            // 原请求正文及关闭行为
	digest        hash.Hash  // 请求正文的 SHA-256 状态
	size          int64      // 实际读取的请求正文长度
	mu            sync.Mutex // 同步传输读取与日志快照
}

// Read 保持原读取语义，同时累计正文长度与摘要。
func (b *perLabHashBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.mu.Lock()
	defer b.mu.Unlock()
	if n > 0 {
		_, _ = b.digest.Write(p[:n])
		b.size += int64(n)
	}
	return n, err
}

// snapshot 在读取锁内取得一致的正文长度和摘要副本。
func (b *perLabHashBody) snapshot() (int64, []byte) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.size, b.digest.Sum(nil)
}

// writeResponse 原样转发状态和响应头，并在复制正文后记录双方摘要。
func (l *perLabService) writeResponse(w http.ResponseWriter, r *http.Request, resp *http.Response, request *perLabHashBody) {
	perLabCopyHeader(w.Header(), resp.Header)
	w.WriteHeader(resp.StatusCode)
	responseHash := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, responseHash), resp.Body)
	if err != nil {
		l.t.Errorf("真实回环响应复制失败：%v", err)
	}
	// 静默模式不逐笔记录，其余日志不含令牌、密钥、参数或正文。
	requestSize, requestDigest := request.snapshot()
	if os.Getenv("PER_LAB_QUIET") != "1" {
		l.t.Logf("PER_LAB method=%s route=%s status=%d requestBytes=%d requestSHA256=%x responseBytes=%d responseSHA256=%x",
			r.Method, r.URL.Path, resp.StatusCode, requestSize, requestDigest, n, responseHash.Sum(nil))
	}
}

// perLabCopyHeader 保留缓存策略、会话和其他端到端响应头。
func perLabCopyHeader(target, source http.Header) {
	for key, values := range source {
		for _, value := range values {
			target.Add(key, value)
		}
	}
}

// syncMaterials 串行切换本轮固定链接，首次未配置的变量保持不存在。
func (l *perLabService) syncMaterials() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, key := range l.materialKeys() {
		target := os.Getenv(key)
		// 未变化项保持当前快照，仅变化项重建固定链接。
		if l.links[key] == target {
			continue
		}
		if err := perLabLink(l.root, key, target); err != nil {
			return err
		}
		l.links[key] = target
	}
	return nil
}

// perLabLink 只删除并重建私有链接本身，绝不写入链接目标。
func perLabLink(root, key, target string) error {
	path := filepath.Join(root, key)
	err := os.Remove(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if target == "" {
		return nil
	}
	if !filepath.IsAbs(target) {
		return fmt.Errorf("%s 必须使用绝对材料路径", key)
	}
	// 最终只创建指向已核准绝对路径的私有符号链接。
	return os.Symlink(target, path)
}

// materialKeys 仅第十一批的直授与撤销需要核准件，不改变旧验收进程的环境。
func (l *perLabService) materialKeys() []string {
	if l.synthetic == "" {
		return perLabMaterialKeys
	}
	return append(perLabMaterialKeys[:len(perLabMaterialKeys):len(perLabMaterialKeys)], "PLAT_GRANT_BASIS_FILE")
}
