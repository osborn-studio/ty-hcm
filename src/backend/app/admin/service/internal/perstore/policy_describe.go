// 配置查看与备齐检查只提取已核准政策的受控范围，不复制规则解析或校验。
package perstore

import (
	"slices"

	"go-wind-admin/app/admin/service/internal/flow"
)

// PolicyDescriptor 描述一份已存政策的类别、适用对象和审批步骤。
type PolicyDescriptor struct {
	Subtype string      // 分类白名单子类
	Company string      // 实际业务公司
	Books   []int64     // 适用账套
	Units   []int64     // 适用组织
	Zone    string      // 业务日时区
	Enabled bool        // 登记为真，停用为假，仅暂存清理作业填写
	Form    string      // 固定审批表单，仅审批规则填写
	Object  string      // 目录对象标识，仅审批规则填写
	Steps   []flow.Node // 已核实的审批步骤，仅审批规则填写
}

// DescribePolicy 复用已有解析器核对内容并返回展示和选人计算所需的元数据。
func DescribePolicy(kind string, raw []byte) (PolicyDescriptor, error) {
	spec, err := parsePolicy(kind, raw)
	if err != nil {
		return PolicyDescriptor{}, err
	}
	out := PolicyDescriptor{Subtype: spec.Subtype, Company: spec.Company, Books: slices.Clone(spec.Books), Units: slices.Clone(spec.Units), Zone: spec.Zone}
	// 解析时已确认开关必填。
	if spec.sweep != nil {
		out.Enabled = *spec.sweep.Enabled
	}
	// 只有固定审批规则携带表单、对象和节点。
	if spec.route != nil {
		out.Form, out.Object, out.Steps = spec.route.Form, spec.route.Object, slices.Clone(spec.route.nodes)
	}
	return out, nil
}

// ValidPolicyKindKey 复用政策范围校验，供查看目标校验使用。
func ValidPolicyKindKey(kind, key string) bool {
	return (policyScope{tenantID: 1, kind: kind, key: key}).valid()
}
