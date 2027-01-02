// 仅供独占对象锁内调用，复用私有材料根和导出清除的摘要核对。
package perstore

import (
	"context"
	"errors"
	"os"

	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PurgeObjects 只处理库内核准的随机不可复用对象键，不推导任何用途的期限。
type PurgeObjects struct {
	Refused func(context.Context, per.PurgeOrder) (bool, error) // 受控核实原投递未发或遭拒且已封止，不能推测
}

// Erase 先验投递权限与载体，再删除同一根内的已核对象。
func (PurgeObjects) Erase(ctx context.Context, o per.PurgeOrder) (per.PurgeResult, error) {
	if o.Action != per.PurgeSend {
		return per.PurgeUnknown, roles.ErrConflict
	}
	return purgeLocal(ctx, o)
}

// Probe 严格只读，查见存在不等于旧请求已被拒绝或封止。
func (p PurgeObjects) Probe(ctx context.Context, o per.PurgeOrder) (per.PurgeResult, error) {
	if o.Action != per.PurgeCheck {
		return per.PurgeUnknown, roles.ErrConflict
	}
	result, err := purgeLocal(ctx, o)
	if err != nil || result != per.PurgeUnknown || p.Refused == nil {
		return result, err
	}
	// 已确认该物仍在，只有本次请求的封止证明才能允许重新进入封闭审查。
	closed, err := p.Refused(ctx, o)
	if err != nil {
		return per.PurgeUnknown, roles.ErrConflict
	}
	if closed {
		return per.PurgeRefused, nil
	}
	return per.PurgeUnknown, nil
}

// purgeLocal 未能打开材料库时不能推断某一版本已不存在。
func purgeLocal(ctx context.Context, o per.PurgeOrder) (per.PurgeResult, error) {
	k := o.Key
	if ctx.Err() != nil || k.Tenant <= 0 || k.ID <= 0 || k.UID == "" || k.Epoch <= 0 || o.Version <= 0 ||
		!traceText.MatchString(o.Object) || !digestText.MatchString(o.Digest) || o.Size == 0 || o.Size > per.MaterialLimit {
		return per.PurgeUnknown, roles.ErrInvalid
	}
	root, err := materialRoot()
	if err != nil {
		return per.PurgeUnknown, roles.ErrConflict
	}
	defer cleanup.Finish(root.Close)
	// 查证与删除共用一份精确定位，未命中不得改找同人或同名的其他版本。
	obj := MaterialObject{Key: o.Object, Digest: o.Digest, Size: o.Size}
	if o.Action == per.PurgeSend && eraseVerifiedMaterial(ctx, root, obj) != nil {
		return per.PurgeUnknown, roles.ErrConflict
	}
	result, err := purgeStatus(root, obj)
	if result == per.PurgeAbsent && syncMaterialRoot(root) != nil {
		return per.PurgeUnknown, roles.ErrConflict
	}
	return result, err
}

// syncMaterialRoot 目录落盘后才能报告文件已删，否则断电后文件可能重新出现。
func syncMaterialRoot(root *os.Root) error {
	d, err := root.Open(".")
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// purgeStatus 缺失必须在已打开的同一根内确认。内容漂移或符号链接交人工核实。
func purgeStatus(root *os.Root, obj MaterialObject) (per.PurgeResult, error) {
	_, err := root.Lstat(obj.Key)
	if errors.Is(err, os.ErrNotExist) {
		return per.PurgeAbsent, nil
	}
	if err != nil || exportObjectVerified(root, obj) != nil {
		return per.PurgeUnknown, roles.ErrConflict
	}
	return per.PurgeUnknown, nil
}
