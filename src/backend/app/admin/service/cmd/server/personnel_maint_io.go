// 受控维护命令的输入文件、执行开关和固定错误分类，不把正文或凭据写入错误。
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"
)

const maintFileLimit = 4 << 20 // 单个维护清单最多 4 MiB。

// maintIO 固定一次命令的输入、回执和受控环境，测试可独立注入。
type maintIO struct {
	In  io.Reader           // 仅用于无回显终端输入的登录口令。
	Out io.Writer           // 最小化回执输出。
	Env func(string) string // 敏感配置只从当前进程环境读取。
}

// maintStdio 正式命令只使用当前进程标准流和环境，不接受命令行参数。
func maintStdio() maintIO {
	return maintIO{In: os.Stdin, Out: os.Stdout, Env: os.Getenv}
}

var (
	errMaintInput      = errors.New("PER_MAINT_INVALID_INPUT")
	errMaintAuth       = errors.New("PER_MAINT_AUTH_REQUIRED")
	errMaintGate       = errors.New("PER_MAINT_GATE_REFUSED")
	errMaintSamePerson = errors.New("PER_MAINT_SEPARATION_REQUIRED")
	errMaintOutput     = errors.New("PER_MAINT_RECEIPT_UNAVAILABLE")
)

// maintExecute 只有显式开启开关才允许任何写操作或卸载动作。
func maintExecute(env func(string) string) bool {
	return env != nil && env("PLAT_PER_MAINT_EXECUTE") == "1"
}

// readMaintJSON 只接受绝对路径、私有普通文件和单个有界 JSON 对象。
func readMaintJSON(path string, dst any) error {
	body, err := maintPrivateFile(path)
	defer clear(body)
	if err != nil || len(body) == 0 || !utf8.Valid(body) {
		return errMaintInput
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	// 解析后必须恰好到达文件末尾，拒绝拼接的第二份命令。
	if decoder.Decode(dst) != nil || decoder.Decode(new(any)) != io.EOF {
		return errMaintInput
	}
	return nil
}

// maintPrivateFile 要求私有普通文件并在打开后复核同一 inode，避免路径被替换。
func maintPrivateFile(path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		return nil, errMaintInput
	}
	original, err := os.Lstat(path)
	if err != nil || !original.Mode().IsRegular() || original.Mode().Perm()&0077 != 0 || original.Size() > maintFileLimit {
		return nil, errMaintInput
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errMaintInput
	}
	defer func() { _ = f.Close() }()
	return maintReadFile(f, original)
}

// maintReadFile 读取前再次核对文件身份和上限，绝不读取过大正文。
func maintReadFile(f *os.File, original os.FileInfo) ([]byte, error) {
	info, err := f.Stat()
	if err != nil || !os.SameFile(info, original) || info.Mode().Perm()&0077 != 0 || info.Size() > maintFileLimit {
		return nil, errMaintInput
	}
	body, err := io.ReadAll(io.LimitReader(f, maintFileLimit+1))
	if err != nil || len(body) > maintFileLimit || int64(len(body)) != info.Size() {
		clear(body)
		return nil, errMaintInput
	}
	return body, nil
}

// writeMaintJSON 只向当前命令的标准输出写回执，写失败不能当作成功。
func writeMaintJSON(out io.Writer, value any) error {
	if out == nil || json.NewEncoder(out).Encode(value) != nil {
		return errMaintOutput
	}
	return nil
}

// maintKey 生成只含平台标识的受控操作人键，不含姓名、口令或密钥。
func maintRequestKey(raw string) bool {
	return raw != "" && len(raw) <= 64 && utf8.ValidString(raw) && !bytes.ContainsAny([]byte(raw), " \t\r\n")
}
