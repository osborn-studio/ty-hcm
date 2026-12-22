// 文件写入受控目录，以原始账号和受理摘要分隔临时块。
package perstore

import (
	"bytes"
	"errors"
	"fmt"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/perfile"
	"go-wind-admin/app/admin/service/internal/roles"
	"io"
	"os"
)

// ChunkSize 在传输编码和映射字段之外预留空间。
const ChunkSize = 40 << 10

// ImportChunks 版本、权限范围和声明摘要共同派生唯一分块前缀。
type ImportChunks struct {
	Scope, Digest, Format string
	Parts                 uint32
}

// Receive 原分块只能重送相同内容，末块到达时才合成。
func (c ImportChunks) Receive(part uint32, data []byte) (*MaterialObject, error) {
	if !batchDigest.MatchString(c.Scope) || !batchDigest.MatchString(c.Digest) || part == 0 || part > c.Parts || c.Parts > perfile.MaxFile/ChunkSize {
		return nil, roles.ErrInvalid
	}
	if len(data) == 0 || len(data) > ChunkSize || part < c.Parts && len(data) != ChunkSize {
		return nil, roles.ErrInvalid
	}
	root, err := materialRoot()
	// 只使用已配置的私有目录。
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(root.Close)
	if c.Parts == 1 {
		return c.stage(root, data)
	}
	return c.multi(root, part, data)
}

// multi 分块完整写入后才可参加合成。
func (c ImportChunks) multi(root *os.Root, part uint32, data []byte) (*MaterialObject, error) {
	if err := c.put(root, part, data); err != nil || part < c.Parts {
		return nil, err
	}
	raw, err := c.join(root)
	if err != nil {
		return nil, err
	}
	return c.stage(root, raw)
}

// key 文件名永远不采用浏览器提供的原文。
func (c ImportChunks) key(n uint32) string { return fmt.Sprintf("import-%s-%d", c.Scope, n) }

// put 独占写入防止并发时覆盖同一分块。
func (c ImportChunks) put(root *os.Root, n uint32, data []byte) error {
	key := c.key(n)
	f, err := root.OpenFile(key, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		old, err := readPart(root, key)
		if err != nil || !bytes.Equal(old, data) {
			return roles.ErrConflict
		}
		return nil
	}
	if err != nil {
		return err
	}
	// 只处理本次新建的未完成块。
	if err = flushMaterial(f, data); err != nil {
		cleanup.Finish(func() error { return root.Remove(key) })
	}
	return err
}

// readPart 限制落盘后被替换的异常文件。
func readPart(root *os.Root, key string) ([]byte, error) {
	f, err := root.Open(key)
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(f.Close)
	return io.ReadAll(io.LimitReader(f, ChunkSize+1))
}

// join 不信任片段顺序或文件名，逐块核实边界。
func (c ImportChunks) join(root *os.Root) ([]byte, error) {
	raw := make([]byte, 0, int(c.Parts)*ChunkSize)
	for n := uint32(1); n <= c.Parts; n++ {
		data, err := readPart(root, c.key(n))
		if err != nil || len(data) > ChunkSize || len(data) == 0 || n < c.Parts && len(data) != ChunkSize {
			return nil, roles.ErrConflict
		}
		raw = append(raw, data...)
	}
	return raw, nil
}

// stage 先验证文件类型，容器解开与逐行校验留在后台。
func (c ImportChunks) stage(root *os.Root, data []byte) (*MaterialObject, error) {
	zipped := bytes.HasPrefix(data, []byte("PK\x03\x04"))
	if (c.Format != "csv" && c.Format != "xlsx") || zipped != (c.Format == "xlsx") || digest(data) != c.Digest {
		return nil, roles.ErrInvalid
	}
	return writeMaterial(root, c.Format, data)
}

// Remove 仅在原批已保存或明确取消后移除该范围内的临时块。
func (c ImportChunks) Remove() error {
	if c.Parts <= 1 || !batchDigest.MatchString(c.Scope) {
		return nil
	}
	root, err := materialRoot()
	if err != nil {
		return err
	}
	// 清除时不枚举其他任务的文件。
	defer cleanup.Finish(root.Close)
	for n := uint32(1); n <= c.Parts; n++ {
		err = root.Remove(c.key(n))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// StageImport 只供后台写入已验证的报告及内部预检依据。
func StageImport(ext string, raw []byte) (*MaterialObject, error) {
	if len(raw) == 0 || len(raw) > per.MaterialLimit || ext != "xlsx" && ext != "json" {
		return nil, roles.ErrInvalid
	}
	root, err := materialRoot()
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(root.Close)
	return writeMaterial(root, ext, raw)
}
