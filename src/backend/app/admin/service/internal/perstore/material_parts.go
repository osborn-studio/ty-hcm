// 加密分块复用材料根和落盘同步，只允许由上传编号和服务端随机值定位。
package perstore

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"strconv"
	"strings"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PartArea 每个上传尝试独占自己的前缀。
type PartArea struct {
	Tenant int64 // 企业
	Upload int64 // 尝试编号
}

// prefix 分隔数字边界，避免清理相邻编号。
func (a PartArea) prefix() string { return fmt.Sprintf("part-%d-%d-", a.Tenant, a.Upload) }

// NewKey 只在占位或原子写入临时件时调用。
func (a PartArea) NewKey() string { return a.prefix() + rand.Text() }

// VersionKey 定宽版本只代表占位时的登记版本，实际载体仍按密文头和认证标签核实。
func (a PartArea) VersionKey(version int32) string {
	return fmt.Sprintf("v%010d-%s", version, a.NewKey())
}

// NewerPartRange 返回严格高于当前版的键范围，旧式 part 前缀不充当版本依据。
func NewerPartRange(version int32) (string, string) {
	return fmt.Sprintf("v%010d-", int64(version)+1), fmt.Sprintf("v%010d-", int64(math.MaxInt32)+1)
}

// valid 检查完整键，拒绝目录、别名和其他尝试的文件。
func (a PartArea) valid(key string) bool {
	if strings.HasPrefix(key, "v") {
		head, rest, found := strings.Cut(key, "-")
		n, err := strconv.ParseInt(head[1:], 10, 32)
		if !found || err != nil || n <= 0 || head != fmt.Sprintf("v%010d", n) {
			return false
		}
		key = rest
	}
	suffix, ok := strings.CutPrefix(key, a.prefix())
	return a.Tenant > 0 && a.Upload > 0 && ok && traceText.MatchString(suffix)
}

// Put 独占写临时键再原子链接，已存在时由调用者重新验读。
func (a PartArea) Put(key string, sealed []byte) error {
	if !a.valid(key) || len(sealed) == 0 || len(sealed) > ChunkSize+32 {
		return roles.ErrInvalid
	}
	root, err := materialRoot()
	if err != nil {
		return err
	}
	defer cleanup.Finish(root.Close)
	return a.link(root, key, sealed)
}

// link 临时键也受同前缀到期扫描保护。
func (a PartArea) link(root *os.Root, key string, sealed []byte) error {
	tmp := a.NewKey()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer cleanup.Finish(func() error { return root.Remove(tmp) })
	if err = flushMaterial(f, sealed); err != nil {
		return err
	}
	// 已存在时不能覆盖，由调用方重新验读原对象。
	err = root.Link(tmp, key)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	return err
}

// Sealed 限制版本、随机数和认证标签的总开销，禁止直接发给客户端。
func (a PartArea) Sealed(key string) ([]byte, error) {
	if !a.valid(key) {
		return nil, roles.ErrInvalid
	}
	root, err := materialRoot()
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(root.Close)
	// 仅访问本次受控对象。
	f, err := root.Open(key)
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(f.Close)
	return io.ReadAll(io.LimitReader(f, ChunkSize+33))
}

// SweepParts 单轮只遍历一次私有根，删除已封闭上传的完整前缀及随机版本键。
func SweepParts(tenant int64, ids []int64) error {
	_, err := SweepPartPage(context.Background(), tenant, ids)
	return err
}

// SweepPartPage 只有完整遍历私有根后才能确认成功前缀，目录读取失败时整页留待重试。
func SweepPartPage(ctx context.Context, tenant int64, ids []int64) ([]int64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := materialRoot()
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(root.Close)
	dir, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(dir.Close)
	// 跨目录读取批次累计失败，防止后续同前缀的成功删除覆盖早先失败。
	page := partPage{ctx: ctx, tenant: tenant, ids: ids, failed: make(map[int64]error)}
	if err := page.scanParts(root, dir); err != nil {
		return nil, err
	}
	return page.confirmed()
}

// partPage 按上传前缀记录失败，任一版本未删除时整个上传不能回填。
type partPage struct {
	ctx    context.Context // 停机或预算耗尽时停止后续外删。
	tenant int64           // 当前清扫企业。
	ids    []int64         // 事务已封闭的上传。
	failed map[int64]error // 尚不能确认删除的前缀。
}

// confirmed 返回可以独立回填的前缀，并上报本页首个失败。
func (p partPage) confirmed() ([]int64, error) {
	var cleared []int64
	var first error
	for _, id := range p.ids {
		if err := p.failed[id]; err == nil {
			cleared = append(cleared, id)
		} else if first == nil {
			first = err
		}
	}
	return cleared, first
}

// scanParts 逐页扫描，目录之外和不合规范的键一律不动。
func (p partPage) scanParts(root *os.Root, dir fs.ReadDirFile) error {
	for p.ctx.Err() == nil {
		entries, read := dir.ReadDir(256)
		if read != nil && !errors.Is(read, io.EOF) {
			return read
		}
		p.sweepEntries(root, entries)
		if errors.Is(read, io.EOF) {
			return p.ctx.Err()
		}
	}
	// 中断时不交出部分成功清单，后续重新扫描确认。
	return p.ctx.Err()
}

// sweepEntries 同名重复清除安全，其他错误保留封闭状态供下轮重试。
func (p partPage) sweepEntries(root *os.Root, entries []os.DirEntry) {
	for _, entry := range entries {
		if p.ctx.Err() != nil {
			return
		}
		// 仅匹配当前企业的专用分块键。
		for _, id := range p.ids {
			a := PartArea{Tenant: p.tenant, Upload: id}
			if !a.valid(entry.Name()) {
				continue
			}
			// 读取期间可能已经停机，删除前再核一次。
			if p.ctx.Err() != nil {
				return
			}
			err := root.Remove(entry.Name())
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				p.failed[id] = err
			}
			break
		}
	}
}
