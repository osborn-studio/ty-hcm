// 0067 隔离采集、归档和请求中间产物，仅允许扫描本用例新建的目录。
package server_test

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestPER0067Escapes 覆盖逐字节转义以及嵌在编码载荷中不同偏移的号码。
func TestPER0067Escapes(t *testing.T) {
	raw := randomDigits67(16)
	var percent, escaped strings.Builder
	for _, v := range []byte(raw) {
		fmt.Fprintf(&percent, "%%%02X", v)
		fmt.Fprintf(&escaped, "\\u%04x", v)
	}
	tests := []string{percent.String(), escaped.String()}
	// 载荷的前后字节不能改变标记可检测性。
	for _, prefix := range []string{"", "a", "ab"} {
		tests = append(tests, base64.RawURLEncoding.EncodeToString([]byte(prefix+raw+"end")))
	}
	for i, v := range tests {
		if !contains67(v, raw) || contains67(v, "#另一份合成标记#") {
			t.Errorf("编码检测不符 %d", i)
		}
	}
}

// 转义仅匹配两个完整十六进制位，不能因载荷中另一处无效转义而跳过。
var escapedByte67 = regexp.MustCompile(`(%|\\u00)[0-9a-fA-F]{2}`)

// decodeByte67 保留原字节，兼容多字节网址转义。
func decodeByte67(s string) string {
	n, err := strconv.ParseUint(s[len(s)-2:], 16, 8)
	if err != nil {
		return s
	}
	return string([]byte{byte(n)})
}

// embedded67 取完整落在标记内部的六位组，不依赖相邻字符或填充。
func embedded67(text, raw string) bool {
	if len(raw) < 10 {
		return false
	}
	for i := 0; i < 3; i++ {
		body := append(make([]byte, i), raw...)
		encoded := base64.RawStdEncoding.EncodeToString(body)
		stable := encoded[(8*i+5)/6 : len(body)*8/6]
		if strings.Contains(text, stable) || strings.Contains(text, strings.NewReplacer("+", "-", "/", "_").Replace(stable)) {
			return true
		}
	}
	return false
}

// TestPER0067Channels 保存、错误、分块及合件每次返回后检查本次临时载体和缓存限制。
func TestPER0067Channels(t *testing.T) {
	x := startFormal0037(t)
	x.prepareApplicant0037(t, formalApplicant0037{Phone: "+86139" + randomDigits67(8), Card: randomDigits67(16)})
	v, f := x.selfOpen0035(t, x.register0037(t))
	p := applicant67(t, x)
	p.markers["改后手机"] = "13900000002"
	raw := draftImage(t)
	p.photo(raw)
	// 临时目录和采集器只在当前合成办理期间有效。
	p.watch(f)
	p.watchFiles67(f)
	selfSaveFlow0035(t, x, v, f)
	v.selfPhotoBytes37(t, f, "ID_BOTH", raw)
	p.inspect67()
	p.archive67()
}

// watchFiles67 固定为当前测试创建的材料和来源根目录，禁止跟随软链接。
func (p *probe67) watchFiles67(f *fixture) {
	temp := p.t.TempDir()
	p.t.Setenv("TMPDIR", temp)
	roots := []string{temp, os.Getenv("PLAT_PER_MATERIAL_DIR"), os.Getenv("PLAT_PER_SOURCE_DIR")}
	next := f.http
	f.http = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
		if w.Header().Get("Cache-Control") != "no-store" {
			p.t.Error("人事响应可被缓存")
		}
		// 缓存键和错误响应头也不能带入本人资料。
		p.scan("响应头", fmt.Sprint(w.Header()))
		for _, root := range roots {
			ensure(p.t, filepath.WalkDir(root, p.checkFile67))
		}
	})
}

// checkFile67 文件名与内容分别检查，不能因非普通文件漏验。
func (p *probe67) checkFile67(path string, entry fs.DirEntry, err error) error {
	if err != nil {
		return err
	}
	p.scan("临时文件名", entry.Name())
	if entry.IsDir() {
		return nil
	}
	if !entry.Type().IsRegular() {
		p.t.Fatal("未知临时载体")
	}
	// 仅读取用例目录内已确认的普通文件。
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	defer clear(b)
	p.scan("临时文件内容", string(b))
	return nil
}

// archive67 将本次日志与拒绝报告完整采集到独立内存归档，解压核对后再查标记。
func (p *probe67) archive67() {
	if p.logs.Len() == 0 || p.replies.Len() == 0 {
		p.t.Fatal("缺日志或拒绝样本")
	}
	var buf bytes.Buffer
	zip := gzip.NewWriter(&buf)
	collected := bytes.Join([][]byte{p.logs.Bytes(), p.replies.Bytes()}, []byte("\n"))
	defer clear(collected)
	_, err := zip.Write(collected)
	ensure(p.t, err)
	ensure(p.t, zip.Close())
	// 压缩字节不能直接作为未泄漏的证据。
	reader, err := gzip.NewReader(&buf)
	ensure(p.t, err)
	raw, err := io.ReadAll(reader)
	ensure(p.t, err)
	defer clear(raw)
	ensure(p.t, reader.Close())
	if !bytes.Equal(raw, collected) {
		p.t.Fatal("采集归档不完整")
	}
	p.scan("解压归档", string(raw))
}
