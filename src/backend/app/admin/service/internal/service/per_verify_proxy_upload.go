// 代录照片上传复用本人分块与归单，只把身份和权限换成当前经办与代录方式。
package service

import (
	"bytes"
	"context"
	"fmt"
	"time"

	adminv1 "go-wind-admin/api/gen/go/admin/service/v1"
	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/directory"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
)

// UploadEntryProxyPhoto 当前经办为代录稿上传证件或银行卡照片。
func (s *Platform) UploadEntryProxyPhoto(ctx context.Context, q *api.EntryProxyUploadRequest) (*api.EntryProxyUploadReply, error) {
	return approvalCall(ctx, s, q, func(w directory.Workflow) (*api.EntryProxyUploadReply, error) {
		if s.Materials == nil || s.Database == nil {
			return nil, errVerifyDependency
		}
		cmd, err := parseProxyUpload(q)
		if err != nil {
			return nil, err
		}
		auth, err := w.PrepareProxyUpload(ctx, cmd)
		if err != nil {
			return nil, err
		}
		if auth.Replay {
			return proxyUploadAttached(auth.Command, auth.Asset, auth.Edition), nil
		}
		return s.runProxyUpload(ctx, auth, cmd, q)
	})
}

// parseProxyUpload 复用本人上传输入校验和意图摘要，避免两套分块规则。
func parseProxyUpload(q *api.EntryProxyUploadRequest) (directory.ProxyUploadCommand, error) {
	target, err := directory.ParseVerifyTarget(q.GetTarget())
	if err != nil {
		return directory.ProxyUploadCommand{}, roles.ErrInvalid
	}
	in := &adminv1.MyEntryUpload{CaseId: target.Case, Revision: target.Revision, Version: target.Version, Epoch: target.Epoch,
		RequestId: q.GetRequestId(), Phase: q.GetPhase(), Category: q.GetCategory(), Edition: q.GetEdition(),
		Sequence: q.GetSequence(), Extension: q.GetExtension(), Size: q.GetSize(), Digest: q.GetDigest(),
		Ordinal: q.GetOrdinal(), Content: q.GetContent(), PartDigest: q.GetPartDigest()}
	if !selfUploadInput(in) {
		return directory.ProxyUploadCommand{}, roles.ErrInvalid
	}
	return directory.ProxyUploadCommand{Target: target, Request: q.GetRequestId(), Digest: selfUploadDigest(in),
		Category: q.GetCategory(), Replay: q.GetPhase() == "ATTACH"}, nil
}

// runProxyUpload 按阶段执行分块接收或归单，并在合件后记录原件定位。
func (s *Platform) runProxyUpload(ctx context.Context, auth directory.ProxyUpload, cmd directory.ProxyUploadCommand, q *api.EntryProxyUploadRequest) (*api.EntryProxyUploadReply, error) {
	store := s.Materials(auth.Tenant)
	if store.DB == nil || store.Keys == nil {
		return nil, errVerifyDependency
	}
	store.Session = auth.Session
	m := data.ProxyMaterials{Store: store, Review: proxyReviewCommand(auth, cmd)}
	p := proxyUploadPlan(auth, cmd, q)
	// 分块仓储沿用业务流程的显式条件和企业锁，不开放普通用户视角。
	return s.projectProxyUpload(viewer.NewSystemViewerContext(ctx), m, p, q)
}

// proxyReviewCommand 上传命令由锁内已核经办和当前页面版本构造。
func proxyReviewCommand(auth directory.ProxyUpload, cmd directory.ProxyUploadCommand) data.EntryReviewCommand {
	return data.EntryReviewCommand{Tenant: auth.Tenant, Book: auth.Book, Member: auth.Member, Binding: auth.Binding,
		Actor: auth.Actor, OwnerEpoch: auth.OwnerEpoch, Target: auth.Target, Command: auth.Command,
		At: time.Now().UTC(), Digest: cmd.Digest, Action: "PROXY_SAVE", Permitted: auth.Permitted}
}

// proxyUploadPlan 目标、槽位和文件指纹只取页面已校验输入和锁内原单。
func proxyUploadPlan(auth directory.ProxyUpload, cmd directory.ProxyUploadCommand, q *api.EntryProxyUploadRequest) data.UploadPlan {
	return data.UploadPlan{Tenant: auth.Tenant, Book: auth.Book, Case: auth.Target.Case, Member: auth.Member, Binding: auth.Binding,
		Actor: auth.Actor, Command: auth.Command, Target: fmt.Sprintf("entry/%d/%d", auth.Target.Case, auth.Target.Revision),
		Category: q.GetCategory(), Sequence: q.GetSequence(), Edition: q.GetEdition(), Extension: q.GetExtension(),
		Size: q.GetSize(), Digest: q.GetDigest()}
}

// projectProxyUpload 三个阶段的回执只带进度和归单定位。
func (s *Platform) projectProxyUpload(ctx context.Context, m data.ProxyMaterials, p data.UploadPlan, q *api.EntryProxyUploadRequest) (*api.EntryProxyUploadReply, error) {
	switch q.GetPhase() {
	case "BEGIN":
		ticket, err := m.Upload().Begin(ctx, p)
		if err != nil {
			return nil, err
		}
		return &api.EntryProxyUploadReply{UploadId: p.Command, CommandId: p.Command, State: ticket.State}, nil
	case "PART":
		return proxyUploadPart(ctx, m, p, q)
	default:
		return s.attachProxyUpload(ctx, m, p, q.GetCategory())
	}
}

// proxyUploadPart 接收单块并返回已接收块数，不暴露临时路径。
func proxyUploadPart(ctx context.Context, m data.ProxyMaterials, p data.UploadPlan, q *api.EntryProxyUploadRequest) (*api.EntryProxyUploadReply, error) {
	n, err := m.Upload().Receive(ctx, data.UploadPart{Plan: p, Ordinal: q.GetOrdinal(), Size: int64(len(q.GetContent())),
		Digest: q.GetPartDigest(), Content: bytes.NewReader(q.GetContent())})
	if err != nil {
		return nil, err
	}
	return &api.EntryProxyUploadReply{UploadId: p.Command, CommandId: p.Command, Received: int32(n), State: "RECEIVED"}, nil
}

// attachProxyUpload 合件归单后在同一命令记录原件定位，重试只回读不回写。
func (s *Platform) attachProxyUpload(ctx context.Context, m data.ProxyMaterials, p data.UploadPlan, category string) (*api.EntryProxyUploadReply, error) {
	asset, err := m.Attach(ctx, p, category)
	if err != nil {
		return nil, err
	}
	if err = markProxyUploadAttached(ctx, s.Database, p.Command, asset.ID, asset.Edition); err != nil {
		return nil, err
	}
	return proxyUploadAttached(p.Command, asset.ID, asset.Edition), nil
}

// markProxyUploadAttached 记录本次合件的原件号和版本供断网重试回读。
func markProxyUploadAttached(ctx context.Context, db *ent.Client, command, asset, edition int64) error {
	sys := viewer.NewSystemViewerContext(ctx)
	attempt := roles.AttemptTransaction(sys, db, func(tx *ent.Tx) error {
		return tx.HcmCommand.UpdateOneID(command).SetResultRef(fmt.Sprintf("asset:%d:%d", asset, edition)).Exec(sys)
	})
	return attempt.Err
}

// proxyUploadAttached 合件回执只返回原件编号和版本。
func proxyUploadAttached(command, asset, edition int64) *api.EntryProxyUploadReply {
	return &api.EntryProxyUploadReply{UploadId: command, CommandId: command, State: "ATTACHED", AssetId: asset, AssetEdition: edition}
}
