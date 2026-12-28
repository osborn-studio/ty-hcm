// 受控恢复复清只装配既有 PurgeRecovery，不新增第二套清单、封闭或删除规则。
package service

import (
	"context"
	"errors"
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
)

// PersonnelReclean 一次库外核准的隔离复清指令，证明由签发方验签、进度由独立副本核实。
type PersonnelReclean struct {
	DB      *ent.Client                 // 隔离恢复库
	Keys    *data.PersonnelKeys         // 已登记的企业密钥
	At      time.Time                   // 本次维护时点
	Proof   data.RestoreProof           // 已验签清单内容
	Journal data.PurgeJournal           // 快照外连续副本与最新进度
	Gate    func(context.Context) error // 隔离库与停写核验，缺失拒绝
}

// Run 先核隔离停写和库外进度，再按原封闭事件回放撤权并复清库内密文。
func (j PersonnelReclean) Run(ctx context.Context) error {
	key := j.Proof.Seal.Key
	if !j.valid(key) {
		return data.ErrPurgePending
	}
	if err := j.Gate(ctx); err != nil {
		return errors.Join(data.ErrPurgePending, err)
	}
	repo := data.PurgeAssemblyWithOptions(data.PurgeAssemblyOptions{DB: j.DB, Keys: j.Keys, Tenant: key.Tenant, At: j.At, Journal: j.Journal})
	if repo.Store.Keys == nil {
		return roles.ErrForbidden
	}
	repo.Record = data.PurgeVerifyRecord(j.Journal)
	job := data.PurgeRecovery{Repo: repo, Latest: j.latest}
	return job.Reclean(ctx, key)
}

// valid 只接受完整身份、代次及正数进度，缺失独立副本或门禁一律拒绝。
func (j PersonnelReclean) valid(key per.PurgeKey) bool {
	return j.DB != nil && j.Keys != nil && j.Journal != nil && j.Gate != nil && !j.At.IsZero() &&
		key.Tenant > 0 && key.ID > 0 && key.UID != "" && key.Item != "" && key.Epoch == 1 &&
		j.Proof.Through > 0 && j.Proof.Seal.Key == key && j.Proof.Receipt.Key == key
}

// latest 由库外副本核实最新水位及原封闭、清除回执，不信任恢复库或文件自报值。
func (j PersonnelReclean) latest(ctx context.Context, tx *ent.Tx, key per.PurgeKey) (data.RestoreProof, error) {
	latest, err := j.Journal.Current(ctx, tx, key.Tenant)
	if err != nil || latest != j.Proof.Through {
		return data.RestoreProof{}, data.ErrPurgePending
	}
	if j.confirmEvent(ctx, tx, key, j.Proof.Seal.Version) != nil || j.confirmEvent(ctx, tx, key, j.Proof.Receipt.Version) != nil {
		return data.RestoreProof{}, data.ErrPurgePending
	}
	return j.Proof, nil
}

// confirmEvent 核对外部连续副本已有该对象版本的既有事件。
func (j PersonnelReclean) confirmEvent(ctx context.Context, tx *ent.Tx, key per.PurgeKey, version int64) error {
	if err := j.Journal.Confirm(ctx, tx, key, version); err != nil {
		return errors.Join(data.ErrPurgePending, err)
	}
	return nil
}
