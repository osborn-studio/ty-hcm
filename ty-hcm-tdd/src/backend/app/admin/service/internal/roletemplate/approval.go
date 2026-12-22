// Package roletemplate 在已有管理事务内保存企业模板、核准依据和权限变动历史。
package roletemplate

import (
	"bytes"
	"encoding/json"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/app/admin/service/internal/scopecatalog"
	"google.golang.org/protobuf/encoding/protojson"
	"io"
	"os"
	"strings"
)

// approval 由受控文件给出核准依据，不采信请求中的角色名称、适用批次或默认版本。
type approval struct {
	TenantID uint32            `json:"tenantId"` // 所属企业
	RoleID   uint32            `json:"roleId"`   // 角色稳定编号
	Code     string            `json:"code"`     // 固定角色编码
	Kind     string            `json:"kind"`     // 企业自定义或预设
	Version  string            `json:"version"`  // 核准版本号
	Batch    string            `json:"batch"`    // 适用的业务批次
	Evidence string            `json:"evidence"` // 核准依据
	Creation bool              `json:"creation"` // 明确核准为该自定义角色的创建模板
	Rules    []json.RawMessage `json:"rules"`    // 业务权限规则
}

// approved 对照企业编号、角色编号、类型与稳定编码，禁止按名称替换。
func approved(tenant uint32, row roles.Row) (approval, error) {
	path := os.Getenv("PLAT_ROLE_TEMPLATE_FILE")
	if path == "" {
		return approval{}, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return approval{}, roles.ErrConflict
	}
	defer cleanup.Finish(file.Close)
	rows, err := readApprovals(file)
	if err != nil {
		return approval{}, err
	}
	return matchApproval(rows, tenant, row)
}

// readApprovals 文件损坏、重复字段、超限或无契约字段都拒绝读取。
func readApprovals(r io.Reader) ([]approval, error) {
	const limit = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || len(raw) > limit || !scopecatalog.ValidDocument(raw) {
		return nil, roles.ErrConflict
	}
	var rows []approval
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&rows) != nil || rows == nil {
		return nil, roles.ErrConflict
	}
	return rows, nil
}

// matchApproval 缺失版本不提供恢复，冲突或伪造的模板阻止整个操作。
func matchApproval(rows []approval, tenant uint32, row roles.Row) (approval, error) {
	var result approval
	seen := map[[2]uint32]bool{}
	for _, entry := range rows {
		key := [2]uint32{entry.TenantID, entry.RoleID}
		if seen[key] || !entry.valid() {
			return approval{}, roles.ErrConflict
		}
		seen[key] = true
		if entry.TenantID != tenant || entry.RoleID != row.ID {
			continue
		}
		if entry.Code != row.Code || entry.Kind != row.Kind {
			return approval{}, roles.ErrConflict
		}
		result = entry
	}
	return result, nil
}

// valid 自定义角色只接受明确标注的创建模板，不从第一次编辑推断。
func (a approval) valid() bool {
	if a.TenantID == 0 || a.RoleID == 0 || a.Rules == nil {
		return false
	}
	for _, s := range []string{a.Code, a.Version, a.Batch, a.Evidence} {
		if strings.TrimSpace(s) == "" || strings.TrimSpace(s) != s {
			return false
		}
	}
	return a.Kind == "PRESET" && !a.Creation || a.Kind == "CUSTOM" && a.Creation
}

// defaults 严格按 Protobuf 的业务字段读取，不允许额外指定人员或管理权限。
func (a approval) defaults() ([]*api.TemplateRule, error) {
	var items []*api.TemplateRule
	for _, raw := range a.Rules {
		item := new(api.TemplateRule)
		if protojson.Unmarshal(raw, item) != nil {
			return nil, roles.ErrConflict
		}
		items = append(items, item)
	}
	return items, nil
}
