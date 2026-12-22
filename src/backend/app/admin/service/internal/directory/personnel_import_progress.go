// 进度和领取查询只能沿用原受理，重新核实当前权限。
package directory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	// 进度依赖从当前事务取回。
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperbatch"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
	"time"
)

// ErrImportLimit 映射为统一的频率限制。
var ErrImportLimit = errors.New("文件请求超过频率限制")

// ImportProgress 重启后仍能按原命令定位未完成的预检。
func (s SelfAccess) ImportProgress(ctx context.Context, q *api.PersonnelImportQueryRequest) (*api.PersonnelImportProgressReply, error) {
	var out *api.PersonnelImportProgressReply
	err := s.fileWork(ctx, q.ObjectId, false, func(x *importSession) error {
		cmd, err := x.findImport(q.RequestId)
		if err != nil {
			return err
		}
		if cmd == nil {
			// 缺少受理不能返回成功的零条。
			return roles.ErrNotFound
		}
		out, err = x.progress(cmd)
		return err
	})
	if err != nil {
		return nil, err
	}
	s.scheduleImport(q, out)
	return out, nil
}

// batch 命令、摘要、原账号和绑定均不能串用。
func (x *importSession) batch(cmd *ent.HcmCommand) (*ent.HcmPerBatch, error) {
	if cmd == nil {
		return nil, roles.ErrNotFound
	}
	row, err := x.Tx.HcmPerBatch.Query().Where(hcmperbatch.TenantID(cmd.TenantID), hcmperbatch.BookID(x.Actor.BookID),
		hcmperbatch.Kind("IMPORT"), hcmperbatch.CommandID(cmd.ID), hcmperbatch.Digest(cmd.RequestDigest),
		hcmperbatch.OwnerID(int64(x.Actor.UserID)), hcmperbatch.BindingID(x.binding)).Only(x.ctx)
	if ent.IsNotFound(err) {
		return nil, roles.ErrNotFound
	}
	return row, err
}

// importReply 不暴露内部分块路径、权限或资料字段。
func importReply(b *ent.HcmPerBatch) *api.PersonnelImportProgressReply {
	out := &api.PersonnelImportProgressReply{BatchId: fmt.Sprint(b.ID), State: b.State, Digest: b.Digest, ExpiresAt: b.ExpiresAt.UTC().Format(time.RFC3339Nano)}
	if b.State == "FAILED" {
		out.Issue = "FILE_INVALID"
	}
	return out
}

// progress 未完工时只给出处理状态，已完工才显示合计。
func (x *importSession) progress(cmd *ent.HcmCommand) (*api.PersonnelImportProgressReply, error) {
	b, err := x.batch(cmd)
	if err != nil {
		return nil, err
	}
	out := importReply(b)
	if !x.Now.Before(b.ExpiresAt) {
		out.State = "EXPIRED"
		// 到期后不再提供内容相关的进度。
		return out, nil
	}
	if b.State != "WAITING" && b.State != "COMPLETED" {
		return out, nil
	}
	return x.statistics(b, out)
}

// statistics 汇总来自不可变结果文件记录。
func (x *importSession) statistics(b *ent.HcmPerBatch, out *api.PersonnelImportProgressReply) (*api.PersonnelImportProgressReply, error) {
	a, err := x.artifact(b, "REPORT")
	if err != nil {
		return nil, err
	}
	var stats importStats
	if json.Unmarshal(a.Manifest, &stats) != nil || stats.Version != 1 {
		return nil, roles.ErrConflict
	}
	out.Count, out.Errors = stats.Count, stats.Errors
	out.Eligible, err = x.eligible(b)
	return out, err
}

// eligible 规则签认必须在受理和回查时同时成立。
func (x *importSession) eligible(b *ent.HcmPerBatch) (bool, error) {
	if b.State != "WAITING" {
		return false, nil
	}
	return x.currentRule(b)
}

// currentRule 受理与逐组提交均要核实同一版本的模板和权限。
func (x *importSession) currentRule(b *ent.HcmPerBatch) (bool, error) {
	var cfg importFilter
	if json.Unmarshal(b.Criteria, &cfg) != nil || cfg.Version != 1 || cfg.Authorization != x.objectKey() {
		return false, roles.ErrConflict
	}
	if cfg.Rule == "" || x.Guard != b.SnapshotVersion {
		return false, nil
	}
	q := perstore.Lookup{Tenant: b.TenantID, Book: b.BookID, Day: x.validToday(), Store: x.store, Key: cfg.Source}
	return q.CurrentImportRule(x.ctx, x.Tx.Client(), cfg.Rule)
}
