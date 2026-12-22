// 原件只保存在管理员指定的非公开根下，数据库引用提交前不可访问。
package perstore

import (
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// MaterialObject 文件对象键不来自文件名，也不提供给界面。
type MaterialObject struct {
	Key       string // 不可猜测的内部键
	Version   string // 原件版本
	Extension string // 已核准的扩展名
	Size      uint64 // 实际字节数
	Digest    string // 原始内容摘要
}

// materialRoot 配置缺失时拒绝写入，不能退回当前路径。
func materialRoot() (*os.Root, error) {
	dir := os.Getenv("PLAT_PER_MATERIAL_DIR")
	if !filepath.IsAbs(dir) {
		return nil, errors.New("人员材料库未配置")
	}
	return os.OpenRoot(dir)
}

// StageMaterial 在业务锁之外校验并独占写入。提交前仅有不携带人员信息的临时对象。
func StageMaterial(name string, raw []byte) (*MaterialObject, error) {
	ext, err := per.CheckMaterial(name, raw)
	if err != nil {
		return nil, roles.ErrInvalid
	}
	root, err := materialRoot()
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(root.Close)
	return writeMaterial(root, ext, raw)
}

// writeMaterial 使用随机存储键，不从请求派生本地文件名。
func writeMaterial(root *os.Root, ext string, raw []byte) (*MaterialObject, error) {
	m := &MaterialObject{Key: rand.Text(), Version: rand.Text(), Extension: ext, Size: uint64(len(raw)), Digest: digest(raw)}
	f, err := root.OpenFile(m.Key, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	// 独占成功后才有权清理本次对象。
	if err = flushMaterial(f, raw); err != nil {
		cleanup.Finish(func() error { return root.Remove(m.Key) })
		return nil, err
	}
	return m, nil
}

// flushMaterial 数据写入且同步完成才允许建立授权引用。
func flushMaterial(f *os.File, raw []byte) error {
	_, err := f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

// Discard 只处理未被提交的本次对象。
func (m MaterialObject) Discard() error {
	if !traceText.MatchString(m.Key) {
		return roles.ErrInvalid
	}
	root, err := materialRoot()
	if err != nil {
		return err
	}
	defer cleanup.Finish(root.Close)
	return root.Remove(m.Key)
}

// Bytes 用数据库中的版本、实际大小与摘要回读，内容不同不得发放。
func (m MaterialObject) Bytes() ([]byte, error) {
	if !traceText.MatchString(m.Key) || m.Size == 0 || m.Size > per.MaterialLimit {
		return nil, roles.ErrConflict
	}
	root, err := materialRoot()
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(root.Close)
	return m.readVerified(root)
}

// readVerified 仅在私有根目录内读取完整对象。
func (m MaterialObject) readVerified(root *os.Root) ([]byte, error) {
	f, err := root.Open(m.Key)
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(f.Close)
	// 授权数据与原件再次对照。
	data, err := io.ReadAll(io.LimitReader(f, per.MaterialLimit+1))
	if err != nil {
		return nil, err
	}
	if uint64(len(data)) != m.Size || digest(data) != m.Digest {
		return nil, roles.ErrConflict
	}
	return data, nil
}
