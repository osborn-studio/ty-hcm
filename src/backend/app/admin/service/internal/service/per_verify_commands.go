// 代录类 HTTP 输入转换为统一核验命令，重试只回读不再执行。
package service

import (
	"context"
	"encoding/json"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
)

// proxyReason 仅复制枚举和待密封说明，不接受操作人或时间。
func proxyReason(q *api.EntryProxyReason) ProxyReason {
	if q == nil {
		return ProxyReason{}
	}
	return ProxyReason{Kind: q.GetKind(), Detail: q.GetDetail()}
}

// proxyCall 一次代录 HTTP 请求的目标、请求号和业务输入。
type proxyCall struct {
	target  *api.EntryVerifyTarget // 页面版本
	request string                 // 请求号
	input   ProxyInput             // 已核业务输入
}

// runEntryProxy 所有代录写入共用同一命令边界和回读口。
func (s *Platform) runEntryProxy(ctx context.Context, w directory.Workflow, call proxyCall) (*api.EntryVerifyReceipt, error) {
	if s.Materials == nil {
		return nil, errVerifyDependency
	}
	command, input, err := call.command()
	if err != nil {
		return nil, err
	}
	err = w.VerifyEntry(ctx, command, s.proxyRunner(input))
	if err != nil {
		println("REP_DEBUG verify", err.Error())
		return nil, err
	}
	return readEntryReceipt(ctx, w, command.Target.Case)
}

// command 解析页面版本并生成统一受理命令。
func (c proxyCall) command() (directory.VerifyCommand, ProxyInput, error) {
	parsed, err := directory.ParseVerifyTarget(c.target)
	if err != nil {
		return directory.VerifyCommand{}, ProxyInput{}, err
	}
	in := c.input
	in.Target = data.FormTarget{Case: parsed.Case, Revision: parsed.Revision, Version: parsed.Version, Epoch: parsed.Epoch}
	in.Request = c.request
	command := directory.VerifyCommand{Target: parsed, Kind: "proxyFill", Action: in.Action, Request: c.request, Summary: proxySummary(in)}
	return command, in, nil
}

// proxyRunner 在统一企业锁内执行一次代录，已有回执只回读。
func (s *Platform) proxyRunner(in ProxyInput) func(context.Context, *ent.Tx, *directory.VerifyWork) error {
	return func(ctx context.Context, tx *ent.Tx, work *directory.VerifyWork) error {
		if work.Prior {
			return nil
		}
		port := &entryVerifyPort{work: work, store: s.Materials(work.Doc.TenantID)}
		return (ProxyService{Port: port, Rules: entryProfileRules{}}).Change(ctx, tx, in)
	}
}

// proxySummary 摘要只供统一命令再次散列，不写请求日志或结果回执。
func proxySummary(in ProxyInput) string {
	// 敏感值只参与内存中的规范化摘要，不能因日志省略标记而漏出幂等差异。
	body := struct {
		ProxyInput
		Values     map[string]string `json:"values"`
		Correction string            `json:"correction"`
	}{ProxyInput: in, Values: in.Values, Correction: in.Correction}
	raw, _ := json.Marshal(body)
	return string(raw)
}

// readEntryReceipt 命令完成后从锁内原单生成回执，不重放业务写入。
func readEntryReceipt(ctx context.Context, w directory.Workflow, caseID int64) (*api.EntryVerifyReceipt, error) {
	var out *api.EntryVerifyReceipt
	err := w.VerifyEntryRead(ctx, caseID, func(ctx context.Context, _ *ent.Tx, work *directory.VerifyWork) error {
		if err := work.Refresh(ctx); err != nil {
			return err
		}
		state, err := work.ReadVerifyState(ctx)
		if err != nil {
			return err
		}
		view := verificationView(state)
		out = &api.EntryVerifyReceipt{Target: view.GetTarget(), Stage: view.GetStage(), Mode: view.GetMode(), Confirmation: view.GetConfirmation()}
		return nil
	})
	return out, err
}
