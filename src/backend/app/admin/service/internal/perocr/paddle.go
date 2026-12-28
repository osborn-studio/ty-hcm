// Package perocr 只通过本机私有 Unix 套接字交付一张图片和一个字段号，没有网络地址选项。
package perocr

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	_ "image/jpeg" // 登记 JPEG 头部解析。
	_ "image/png"  // 登记 PNG 头部解析。
	"io"
	"net"
	"os"
	"path/filepath"
	"time"

	"go-wind-admin/app/admin/service/internal/cleanup"
)

// Timeout 超时不得保留排队的图片。子进程也设更短的硬截止。
const Timeout = 8 * time.Second

// errReader 不包含系统路径、图片、识别结果或进程输出。
var errReader = errors.New("本机识别不可用")

// Result 仅供提交当前项比对，敏感读数不能序列化。
type Result struct {
	Text     string `json:"-"` // 单个字段
	Obscured bool   // 仅用于提示人工核实
}

// Read 识别上限独立于业务提交上限，超出时只转人工。
func Read(ctx context.Context, dir, field string, body []byte) (Result, error) {
	if len(body) == 0 || len(body) > 20<<20 {
		return Result{}, errReader
	}
	c, kind, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || (kind != "png" && kind != "jpeg") || !validSize(c.Width, c.Height) {
		return Result{}, errReader
	}
	limited, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	return exchange(limited, dir, field, body)
}

// validSize 先限制单边再限制像素数，防止解码后占用过大。
func validSize(w, h int) bool {
	return w > 0 && h > 0 && w <= 8192 && h <= 8192 && w*h <= 12000000
}

// Ready 启动装配复用私有目录与套接字核对，未就绪时由调用方停用本机识别。
func Ready(dir string) bool {
	// 只检查部署方给定的私有目录和本机套接字，不建立连接或读取模型。
	_, err := endpoint(dir)
	return err == nil
}

// endpoint 目录只能由部署方指定。拒绝抽象命名空间、符号链接与共享可写目录。
func endpoint(dir string) (string, error) {
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return "", errReader
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", errReader
	}
	// 只连接固定名称的文件系统套接字。
	p := filepath.Join(dir, "reader.sock")
	sock, err := os.Lstat(p)
	if err != nil || sock.Mode()&os.ModeSocket == 0 {
		return "", errReader
	}
	return p, nil
}

// exchange 仅连接文件系统内的本机进程，取消时解除阻塞并丢弃迟到结果。
func exchange(ctx context.Context, dir, field string, body []byte) (Result, error) {
	path, err := endpoint(dir)
	deadline, ok := ctx.Deadline()
	if err != nil || !ok {
		return Result{}, errReader
	}
	c, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if err != nil {
		return Result{}, errReader
	}
	defer cleanup.Finish(c.Close)
	stop := context.AfterFunc(ctx, func() { _ = c.SetDeadline(time.Now()) })
	defer stop()
	// 永不重发图片，失败只走人工。
	if c.SetDeadline(deadline) != nil || ctx.Err() != nil || transmit(c, field, body) != nil {
		return Result{}, errReader
	}
	return receive(ctx, c, field)
}

// receive 最多一个状态符和 120 个 UTF-8 字符，读到明确结束才采纳。
func receive(ctx context.Context, c io.Reader, field string) (Result, error) {
	var buf [482]byte
	defer clear(buf[:])
	n, err := io.ReadFull(c, buf[:])
	if ctx.Err() != nil || !errors.Is(err, io.ErrUnexpectedEOF) {
		return Result{}, errReader
	}
	return parsed(field, buf[:n])
}

// transmit 帧内不带文件名、人员资料、请求参数、路径或会话。
func transmit(w io.Writer, field string, body []byte) error {
	code := map[string]byte{"ID_NAME": 'N', "ID_NUMBER": 'I', "ID_TYPE": 'T', "ID_EXPIRY": 'D', "CARD_BANK": 'B', "CARD_NUMBER": 'C', "CARD_HOLDER": 'H'}[field]
	if code == 0 {
		return errReader
	}
	// 先送固定五字节帧头再发图片，不建立额外副本。
	header := [5]byte{code}
	binary.BigEndian.PutUint32(header[1:], uint32(len(body)))
	if n, err := w.Write(header[:]); err != nil || n != len(header) {
		return errReader
	}
	if n, err := w.Write(body); err != nil || n != len(body) {
		return errReader
	}
	return nil
}
