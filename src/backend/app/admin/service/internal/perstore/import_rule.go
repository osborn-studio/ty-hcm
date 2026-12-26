// 来源版本和模板由核准记录确定，缺失时只准预检。
package perstore

import (
	"context"
	"errors"
	"fmt"
	"go-wind-admin/app/admin/service/internal/cleanup"
	"go-wind-admin/app/admin/service/internal/data/ent"
	p "go-wind-admin/app/admin/service/internal/data/ent/hcmperpolicy"
	"go-wind-admin/app/admin/service/internal/roles"
	"io"
)

// ImportPolicy 每个模板均限制来源、门店和使用方式。
type ImportPolicy struct {
	Book     string `json:"bookId"`
	Store    string `json:"store"`
	Source   string `json:"source"`
	Template string `json:"template"`
	Mode     string `json:"mode"`
	Tab      string `json:"tab"`
	Mapping  string `json:"mapping"`
}

// ImportRule 已失效、未签认或不匹配的配置均不能作为采用依据。
func (q Lookup) ImportRule(ctx context.Context, db *ent.Client, expected ImportPolicy) (string, error) {
	row, err := q.policy(ctx, db, "TEMPLATE", q.Key)
	if errors.Is(err, roles.ErrNotFound) || errors.Is(err, roles.ErrConflict) || ent.IsNotSingular(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	// 核准内容匹配全部适用条件。
	var spec ImportPolicy
	if decode(row.Spec, &spec) != nil || spec != expected {
		return "", nil
	}
	return policySignature(row), nil
}

// policySignature 行号和批准依据同时绑定版本。
func policySignature(row *ent.HcmPerPolicy) string {
	return digest([]byte(fmt.Sprintf("%d/%d/%s/%s", row.ID, row.RevisionNo, row.ApprovalRef, row.Digest)))
}

// CurrentImportRule 只核原版，后续新签认的规则不能追认旧批。
func (q Lookup) CurrentImportRule(ctx context.Context, db *ent.Client, approved string) (bool, error) {
	row, err := q.approvedPolicy(ctx, db, policyScope{q.Tenant, "TEMPLATE", q.Key}, p.StateIn("LEGACY", "CONFIRMED"))
	if errors.Is(err, roles.ErrNotFound) || errors.Is(err, roles.ErrConflict) || ent.IsNotSingular(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return approved != "" && policySignature(row) == approved, nil
}

// ImportCriteria 原始选项只从服务器创建的键回读，禁止按请求参数替换映射。
func ImportCriteria(key, sum string) ([]byte, error) {
	if !traceText.MatchString(key) || !batchDigest.MatchString(sum) {
		return nil, roles.ErrConflict
	}
	root, err := materialRoot()
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(root.Close)
	f, err := root.Open(key)
	if err != nil {
		return nil, err
	}
	defer cleanup.Finish(f.Close)
	// 选项只可能来自普通消息的元数据。
	raw, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil || len(raw) > 65536 || digest(raw) != sum {
		return nil, roles.ErrConflict
	}
	return raw, nil
}
