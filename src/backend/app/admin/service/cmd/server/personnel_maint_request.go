// 维护请求幂等、请求级内容摘要和数据库事务锁，不依赖额外表约束。
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"strconv"

	"go-wind-admin/app/admin/service/internal/data/ent"
	e "go-wind-admin/app/admin/service/internal/data/ent/hcmevent"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/pkg/entgo/viewer"
)

const (
	maintConversionRequestAction  = "PER_CONVERSION_REQUEST"  // 转换迁出请求级历史。
	maintConversionTransferAction = "PER_CONVERSION_TRANSFER" // 转换迁出逐件历史。
	maintConversionRequestObject  = "per-conversion/request"  // 转换迁出请求级对象键。
	maintResealAction             = "PER_RESEAL"              // 密钥重封历史。
)

// maintRequestScope 固定一次维护请求的企业、账套、动作和请求号，加锁与查历史共用。
type maintRequestScope struct {
	TenantID   int64  // 企业。
	BookID     int64  // 已选账套。
	Action     string // 命令动作。
	RequestKey string // 请求号。
}

// valid 要求企业、账套、动作和受控请求号齐全。
func (s maintRequestScope) valid() bool {
	return s.TenantID > 0 && s.BookID > 0 && s.Action != "" && maintRequestKey(s.RequestKey)
}

// lockKey 生成请求锁定位，不同企业、账套、动作和请求号互不串行。
func (s maintRequestScope) lockKey() string {
	return strconv.FormatInt(s.TenantID, 10) + "/" + strconv.FormatInt(s.BookID, 10) + "/" + s.Action + "/" + s.RequestKey
}

// lockMaintRequest 用事务级咨询锁串行同一请求，提交或回滚即释放。
func lockMaintRequest(ctx context.Context, db *localdb.Database, scope maintRequestScope) (*sql.Tx, error) {
	if db == nil || !scope.valid() {
		return nil, errMaintGate
	}
	tx, err := db.MaintenanceSQL().BeginTx(ctx, nil)
	if err != nil {
		return nil, errMaintGate
	}
	// 当前模式参与散列，测试隔离模式之间不互相占锁。
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended(current_schema() || '/maint/' || $1, 0))`, scope.lockKey()); err != nil {
		_ = tx.Rollback()
		return nil, errMaintGate
	}
	return tx, nil
}

// maintDigest 计算维护请求内容的稳定摘要，历史只保存摘要不保存原文。
func maintDigest(value any) (string, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return "", errMaintGate
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}

// maintRequestLog 汇总一次请求已有的事件，按写入顺序返回。
type maintRequestLog struct {
	Events []*ent.HcmEvent // 已有请求历史。
}

// completed 返回该请求最后一条完成事件，没有完成记录时为空。
func (l maintRequestLog) completed() *ent.HcmEvent {
	for i := len(l.Events) - 1; i >= 0; i-- {
		if l.Events[i].Outcome == "COMPLETED" {
			return l.Events[i]
		}
	}
	return nil
}

// started 返回该请求最后一条开始事件，用于中断后的续跑定位。
func (l maintRequestLog) started() *ent.HcmEvent {
	for i := len(l.Events) - 1; i >= 0; i-- {
		if l.Events[i].Outcome == "STARTED" {
			return l.Events[i]
		}
	}
	return nil
}

// loadMaintRequest 读取同请求历史并拒绝同请求号的换内容重放。
func loadMaintRequest(ctx context.Context, db *ent.Client, scope maintRequestScope, digest string) (maintRequestLog, error) {
	if digest == "" {
		return maintRequestLog{}, errMaintGate
	}
	rows, err := maintEventsByRequest(ctx, db, scope)
	if err != nil {
		return maintRequestLog{}, err
	}
	// 新写入的请求摘要必须一致；旧历史没有摘要字段时只按原动作兼容读取。
	for _, row := range rows {
		detail, err := maintDetailsOf(row)
		if err != nil || detail.RequestDigest != "" && detail.RequestDigest != digest {
			return maintRequestLog{}, errMaintGate
		}
	}
	return maintRequestLog{Events: rows}, nil
}

// maintDetailsOf 解码一条历史的最小摘要，损坏摘要按拒绝处理。
func maintDetailsOf(row *ent.HcmEvent) (maintEventDetails, error) {
	var detail maintEventDetails
	if row == nil || json.Unmarshal(row.Details, &detail) != nil {
		return maintEventDetails{}, errMaintGate
	}
	return detail, nil
}

// updateMaintEventDetails 更新请求级进度摘要，不改变操作人和跟踪号。
func updateMaintEventDetails(ctx context.Context, db *ent.Client, id int64, detail maintEventDetails) error {
	if db == nil || id <= 0 {
		return errMaintGate
	}
	payload, err := json.Marshal(detail)
	if err != nil {
		return errMaintGate
	}
	n, err := db.HcmEvent.Update().Where(e.ID(id)).SetDetails(payload).Save(viewer.NewSystemViewerContext(ctx))
	if err != nil || n != 1 {
		return errMaintGate
	}
	return nil
}

// maintEventsByRequest 读取同请求某动作的历史事件，按写入顺序返回。
func maintEventsByRequest(ctx context.Context, db *ent.Client, scope maintRequestScope) ([]*ent.HcmEvent, error) {
	if db == nil || !scope.valid() {
		return nil, errMaintGate
	}
	rows, err := db.HcmEvent.Query().Where(e.TenantID(scope.TenantID), e.BookID(scope.BookID), e.EventCode(scope.Action), e.TraceID(scope.RequestKey)).
		Order(ent.Asc(e.FieldID)).All(viewer.NewSystemViewerContext(ctx))
	if err != nil {
		return nil, errMaintGate
	}
	return rows, nil
}
