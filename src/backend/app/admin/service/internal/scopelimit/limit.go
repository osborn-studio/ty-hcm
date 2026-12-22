// Package scopelimit 在调用方已锁定的授权事务内修订业务角色上限。
package scopelimit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmgrant"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
)

// Object 是核准目录已展开的一条完整叶级范围，不得跨条拼接条件。
type Object struct {
	Kind   string `json:"kind"`   // 对象类型
	Key    string `json:"key"`    // 稳定对象键
	Group  string `json:"group"`  // 附加工资组限制，空表示无附加条件
	Source string `json:"source"` // 核准关系版本
}

// Input 由服务端核对管理范围、角色状态、可转授权及业务目录后构造。
type Input struct {
	TenantID     int64                 // 企业
	BookID       int64                 // 账套
	RoleID       int64                 // 平台角色
	PermissionID int64                 // 业务权限目录
	MenuID       int64                 // 业务菜单目录
	Resource     string                // 业务资源
	Action       string                // 原子动作
	Reason       string                // 本次变更依据
	At           time.Time             // 取得事务锁后的判定时刻
	Until        time.Time             // 新上限的失效时刻
	Objects      []Object              // 该事项允许的对象集合
	Profile      *scopecatalog.Profile // 当前事项核准的字段和流程条件
}

// Rule 通过长度前缀保留字段边界，在同一企业账套内区分角色、资源和动作。
func Rule(roleID int64, resource, action string) string {
	digest := sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%s%d:%s", roleID, len(resource), resource, len(action), action)))
	return "scope:" + base64.RawURLEncoding.EncodeToString(digest[:])
}

// Decode 还原本包持久化的叶级范围。
func Decode(g *ent.HcmGrant) ([]Object, error) {
	if g == nil {
		return nil, roles.ErrConflict
	}
	var objects []Object
	decoder := json.NewDecoder(bytes.NewReader(g.Ceiling))
	decoder.DisallowUnknownFields()
	// 不接受残缺、附加限制未知或包含多段 JSON 的历史授权。
	if err := decoder.Decode(&objects); err != nil || decoder.Decode(new(any)) != io.EOF || objects == nil || !validObjects(objects) {
		return nil, roles.ErrConflict
	}
	return objects, nil
}

// Apply 在外层事务中写入上限，不在此处提交或改变成员身份。
func Apply(ctx context.Context, tx *ent.Tx, in Input) (int64, error) {
	if tx == nil || !in.valid() {
		return 0, roles.ErrInvalid
	}
	s := revision{Input: in, ctx: ctx, tx: tx}
	return s.write()
}

// write 同一事务中关闭旧修订，追加上限并批量迁移有效范围。
func (s *revision) write() (int64, error) {
	// 先关闭旧授权，连续修订不重叠。
	if err := s.prepare(); err != nil {
		return 0, err
	}
	// 新旧授权使用同一时间边界。
	g, err := s.insert(s.ctx, s.tx, s.number)
	if err != nil {
		return 0, err
	}
	// 只延续仍在上限内的原成员分配。
	if err = s.carry(g.ID); err != nil {
		return 0, err
	}
	// 企业级权限关联汇总所有账套仍适用的允许规则。
	if err = s.project(); err != nil {
		return 0, err
	}
	return g.ID, nil
}

// insert 业务上限仅采用原目录核准的字段和流程用途。
func (in Input) insert(ctx context.Context, tx *ent.Tx, revision int32) (*ent.HcmGrant, error) {
	row, err := in.buildGrant(tx, revision)
	// 单项与企业模板共用同一份授权结构。
	if err != nil {
		return nil, err
	}
	return row.Save(ctx)
}

// buildGrant 组装尚未写入的业务权限修订。
func (in Input) buildGrant(tx *ent.Tx, revision int32) (*ent.HcmGrantCreate, error) {
	// 空集合也用数组表达，避免以空值冒充默认开放。
	if in.Objects == nil {
		in.Objects = []Object{}
	}
	raw, err := json.Marshal(in.Objects)
	if err != nil {
		return nil, err
	}
	// 上限以明示条件为准。
	row := tx.HcmGrant.Create().SetTenantID(in.TenantID).SetBookID(in.BookID).SetRoleID(in.RoleID).
		SetRuleKey(Rule(in.RoleID, in.Resource, in.Action)).SetRevisionNo(revision).
		SetResourceCode(in.Resource).SetActionCode(in.Action).SetReason(in.Reason).
		SetPermissionID(in.PermissionID).SetMenuID(in.MenuID).SetMenuEnabled(len(in.Objects) > 0).
		SetEffect("ALLOW").SetCeiling(raw).SetValidFrom(in.At).SetValidUntil(in.Until)
	return in.withProfile(row)
}

// revision 保存锁后事务中读取的上一修订。
type revision struct {
	Input                    // 已核实的输入
	ctx      context.Context // 系统视图
	tx       *ent.Tx         // 当前授权事务
	previous *ent.HcmGrant   // 上一修订
	number   int32           // 新修订序号
}

// prepare 按稳定规则编号加载最新修订，过期修订也参与编号。
func (s *revision) prepare() error {
	s.number = 1
	g, err := s.tx.HcmGrant.Query().Where(hcmgrant.TenantID(s.TenantID), hcmgrant.BookID(s.BookID),
		hcmgrant.RuleKey(Rule(s.RoleID, s.Resource, s.Action))).Order(ent.Desc(hcmgrant.FieldRevisionNo)).First(s.ctx)
	// 第一次配置该事项。
	if ent.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.closeGrant(g)
}

// closeGrant 仅关闭仍生效的上一修订。
func (s *revision) closeGrant(g *ent.HcmGrant) error {
	// 同一规则下不接管其他角色、动作或拒绝规则。
	if g.RoleID != s.RoleID || g.ActionCode != s.Action || g.ResourceCode != s.Resource || g.Effect != "ALLOW" || g.ValidFrom.After(s.At) {
		return roles.ErrConflict
	}
	// 历史修订参与编号，不能延后原来的撤销。
	s.number, s.previous = g.RevisionNo+1, g
	if !cutoff(g.ValidUntil, g.RevokedAt).After(s.At) {
		return nil
	}
	if !MatchesProfile(g, s.Profile) {
		return roles.ErrConflict
	}
	// 仅缩短开放期限，不改动原始有效期。
	return s.tx.HcmGrant.UpdateOne(g).SetRevokedAt(s.At).AddVersion(1).Exec(s.ctx)
}
