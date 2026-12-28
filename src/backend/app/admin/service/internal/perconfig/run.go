// 配置命令统一在平台身份核验后调用现有配置事务或部署文件命令，不开放 HTTP。
package perconfig

import (
	"context"
	"encoding/json"
	"io"
	"os"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// WarningView 是命令回执中的业务可读提醒，保留固定代码和步骤。
type WarningView struct {
	Code    string `json:"code"`              // 固定提醒代码
	Step    int    `json:"step,omitempty"`    // 审批步骤号
	Message string `json:"message,omitempty"` // 业务提示
}

// commandReceipt 是准备、核对、作废和拒绝的统一受理回执。
type commandReceipt struct {
	Operation string        `json:"operation"`       // 本次动作
	Result    string        `json:"result"`          // ACCEPTED
	PolicyID  int64         `json:"policyId,string"` // 受理原号
	Warnings  []WarningView `json:"warnings"`        // 固定人数与替补提醒
}

// viewReceipt 在缓存之外附带操作分类，内容来自规则查看结果。
type viewReceipt struct {
	Operation string `json:"operation"` // view
	*directory.PolicyInspection
}

// checkReceipt 附带操作分类，内容来自公司备齐检查结果。
type checkReceipt struct {
	Operation string `json:"operation"` // check
	*directory.ConfigReadiness
}

// keyReceipt 只报告校验值是否补齐，不含密钥或用途。
type keyReceipt struct {
	Operation   string `json:"operation"`   // init-key
	Initialized int    `json:"initialized"` // 本次补齐行数
	Unchanged   int    `json:"unchanged"`   // 已匹配行数
}

// catalogReceipt 附带操作分类，内容来自部署目录核对结果。
type catalogReceipt struct {
	Operation string `json:"operation"` // catalog-check
	*CatalogCheckReport
}

// commandRequest 汇集一次配置命令已读取的文件、口令和输出位置。
type commandRequest struct {
	db       *ent.Client // 已连接平台主库
	in       Input       // 已严格解码的配置内容
	password []byte      // 仅本次登录使用的口令
	out      io.Writer   // 标准输出
}

// RunFromEnv 读取受控配置文件和管道口令，供命令行入口直接调用。
func RunFromEnv(ctx context.Context, db *ent.Client) error {
	in, err := readPersonnelConfig(os.Getenv("PLAT_PER_CONFIG_FILE"))
	if err != nil {
		return err
	}
	password, err := stdinPassword()
	if err != nil {
		return err
	}
	// 无论后续校验是否通过都不保留口令原文。
	defer clear(password)
	return execute(ctx, commandRequest{db: db, in: in, password: password, out: os.Stdout})
}

// execute 先验证平台身份，再按动作调用既有配置事务或文件命令。
func execute(ctx context.Context, req commandRequest) error {
	if err := req.in.Validate(); err != nil {
		return err
	}
	// 口令只用于本次平台登录，登录后立即清零。
	actor, err := login(ctx, req.db, loginCredentials{Username: req.in.Username, BookID: req.in.BookID, Password: req.password})
	clear(req.password)
	if err != nil {
		return err
	}
	service := directory.SelfAccess{User: actor, Store: roles.New(req.db)}
	return executeWith(ctx, service, req.in, req.out)
}

// executeWith 把已核验身份交给对应命令；写命令只走现有配置事务。
func executeWith(ctx context.Context, service directory.SelfAccess, in Input, out io.Writer) error {
	// 准备与决定共用现有配置事务。
	switch in.Operation {
	case OpSubmit, OpConfirm, OpVoid, OpDecline:
		return runCommand(ctx, service, in, out)
	// 查看和备齐检查复用业务读取授权，部署命令另外核权。
	case OpView:
		return runView(ctx, service, in, out)
	case OpCheck:
		return runCheck(ctx, service, in, out)
	case OpInitKey, OpCatalogCheck:
		return service.WithConfigAccess(ctx, in.Operation == OpInitKey, func(tenant int64) error {
			if in.Operation == OpInitKey {
				return runKeyInit(out, tenant)
			}
			return runCatalogCheck(out)
		})
	}
	return ErrInvalid
}

// runCommand 复用现有 ConfigurePolicy 的权限、自然人回避、企业锁和受理摘要。
func runCommand(ctx context.Context, service directory.SelfAccess, in Input, out io.Writer) error {
	command := directory.PolicyCommand{Request: in.RequestKey, Draft: draftOf(in.Draft), Decision: decisionOf(in)}
	receipt, err := service.ConfigurePolicy(ctx, command)
	if err != nil {
		return err
	}
	result := commandReceipt{Operation: in.Operation, Result: "ACCEPTED", PolicyID: receipt.ID, Warnings: warningsOf(receipt.Warnings)}
	return json.NewEncoder(out).Encode(result)
}

// draftOf 只转换业务字段，外部文件不能创建已验证账号或权限上下文。
func draftOf(d *Draft) *perstore.PolicyDraft {
	if d == nil {
		return nil
	}
	return &perstore.PolicyDraft{Kind: d.Kind, Key: d.Key, Revision: d.Revision, From: d.From, Until: d.Until, Proof: d.Proof, Spec: append([]byte(nil), d.Spec...)}
}

// decisionOf 只转换冻结引用，作废和拒绝由动作明确决定。
func decisionOf(in Input) *perstore.PolicyDecision {
	if in.Decision == nil {
		return nil
	}
	d := in.Decision
	return &perstore.PolicyDecision{Kind: d.Kind, Key: d.Key, ID: d.PolicyID, Revision: d.Revision, Version: d.Version,
		Digest: d.Digest, Previous: d.Previous, Void: d.Void || in.Operation == OpVoid, Decline: d.Decline || in.Operation == OpDecline}
}

// warningsOf 只输出固定提醒码、步骤和业务说明，不回显人数或账号。
func warningsOf(warnings []directory.PolicyWarning) []WarningView {
	out := make([]WarningView, 0, len(warnings))
	for _, warning := range warnings {
		item := WarningView{Code: warning.Code, Step: warning.Step, Message: warningMessage(warning.Code)}
		out = append(out, item)
	}
	return out
}

// warningMessage 将固定提醒码转换为业务能看懂的说明。
func warningMessage(code string) string {
	switch code {
	case "PER_POLICY_TOO_FEW_PEOPLE":
		return "经办人与审批人不足两人，请补足合格人员或安排替补。"
	case "PER_POLICY_NO_BACKUP":
		return "本步只有一位合格人员，没有替补；人员失权后单据会卡住。"
	}
	return code
}

// runView 查看规则或资料，输出当前版、待核版、脱敏差异和逐步候选人数。
func runView(ctx context.Context, service directory.SelfAccess, in Input, out io.Writer) error {
	q := directory.PolicyViewQuery{PolicyID: in.Target.PolicyID, Kind: in.Target.Kind, Key: in.Target.Key}
	got, err := service.ViewPolicy(ctx, q)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(viewReceipt{Operation: in.Operation, PolicyInspection: got})
}

// runCheck 检查各公司规则与资料是否备齐，结果逐项定位公司及缺项。
func runCheck(ctx context.Context, service directory.SelfAccess, in Input, out io.Writer) error {
	got, err := service.CheckConfigReadiness(ctx, directory.ConfigReadinessQuery{Companies: in.Companies})
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(checkReceipt{Operation: in.Operation, ConfigReadiness: got})
}

// runKeyInit 初始化受控密钥文件中的校验值，不输出密钥内容。
func runKeyInit(out io.Writer, tenant int64) error {
	report, err := data.InitializePersonnelKeyChecks(os.Getenv("PLAT_PER_KEYS_FILE"), tenant)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(keyReceipt{Operation: OpInitKey, Initialized: report.Initialized, Unchanged: report.Unchanged})
}

// runCatalogCheck 核对部署权限目录覆盖全部代码人事动作。
func runCatalogCheck(out io.Writer) error {
	report, err := CheckCatalog()
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(catalogReceipt{Operation: OpCatalogCheck, CatalogCheckReport: report})
}
