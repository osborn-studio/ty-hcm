// 材料在锁外读取或解析，在写事务内绑定，在真实交付前再次核权。
package directory

import (
	"context"
	"slices"

	api "go-wind-admin/api/gen/go/hcm/service/v1"
	"go-wind-admin/app/admin/service/internal/perstore"
	"go-wind-admin/app/admin/service/internal/roles"
)

// entryFiles 只在单次请求内流转，重放不再插入新文件。
type entryFiles struct {
	retired  []perstore.MaterialObject // 作废确认提交后可删除的独占对象
	staged   *perstore.MaterialObject  // 本次临时对象
	request  *api.PersonnelMaterial    // 申请回读的原件
	selected perstore.MaterialObject   // 服务端取得的内部定位信息
	linked   bool                      // 本次临时对象写入了新引用
}

// AttachEntry 校验人员和材料独立许可后才允许接收原件。
func (s SelfAccess) AttachEntry(ctx context.Context, in *api.PersonnelUploadRequest) (*api.PersonnelDraftReply, error) {
	f := &entryFiles{}
	if _, err := s.entryOperation(ctx, "CHECK", in.Target, f); err != nil {
		return nil, err
	}
	staged, err := perstore.StageMaterial(in.FileName, in.Content)
	if err != nil {
		return nil, err
	}
	f.staged = staged
	// 失败、异常及重放都不能遗留本次未提交的私有文件。
	keep := false
	defer func() {
		if !keep {
			personnelCleanup(staged.Discard)
		}
	}()
	out, err := s.entryOperation(ctx, "UPLOAD", in.Target, f)
	keep = err == nil && f.linked
	return out, err
}

// FetchEntry 原始字节从私有目录取得，返回前还须重新检查修订、绑定和原件。
func (s SelfAccess) FetchEntry(ctx context.Context, in *api.PersonnelDownloadRequest) (*api.PersonnelMaterialBody, error) {
	f := &entryFiles{request: in.Material}
	if _, err := s.entryOperation(ctx, "DOWNLOAD", in.Target, f); err != nil {
		return nil, err
	}
	m := f.selected
	data, err := m.Bytes()
	if err != nil {
		return nil, err
	}
	// 回读期间若撤权或原件变化则丢弃全部内容。
	if _, err = s.entryOperation(ctx, "DOWNLOAD", in.Target, f); err != nil {
		return nil, err
	}
	if f.selected != m {
		return nil, roles.ErrConflict
	}
	media := map[string]string{"pdf": "application/pdf", "png": "image/png", "jpeg": "image/jpeg"}
	return &api.PersonnelMaterialBody{Content: data, MediaType: media[m.Extension], Extension: m.Extension}, nil
}

// materialProof 重放以实际文件摘要和类型为准，不能依赖上传文件名。
func (e *entrySession) materialProof() string {
	if e.files == nil || e.files.staged == nil {
		return ""
	}
	m := e.files.staged
	return m.Digest + "." + m.Extension
}

// execute 核准上传与下载不能从提交表单动作推定。
func (e *entrySession) execute(action string) (*api.PersonnelDraftReply, error) {
	canUpload := e.fileRight("upload")
	canRead := e.fileRight("download")
	if (action == "UPLOAD" || action == "CHECK") && !canUpload || action == "DOWNLOAD" && !canRead {
		return nil, roles.ErrForbidden
	}
	// 上传正文解析前先验证原单归属。
	if action == "CHECK" {
		return e.readEntry(e.input.RevisionId, "CHECK")
	}
	if action == "DOWNLOAD" {
		return e.selectMaterial()
	}
	return e.replyWithFiles(action, canUpload || canRead)
}

// replyWithFiles 对材料不可见者隐藏原件引用和材料状态。
func (e *entrySession) replyWithFiles(action string, visible bool) (*api.PersonnelDraftReply, error) {
	out, err := e.runEntry(action)
	if err != nil {
		return nil, err
	}
	// 删除与按原号重放都从已核实的修订定位文件，不依赖前端上传或下载权限。
	if action == "VOID" {
		return out, e.retireDraft(out.RevisionId)
	}
	if out.State == "VOID" {
		return out, nil
	}
	// 引用信息只交给获权的材料经办人。
	if visible {
		if err = e.listMaterials(out); err != nil {
			return nil, err
		}
	} else {
		out.Missing = slices.DeleteFunc(out.Missing, func(k string) bool { return k == "material" })
	}
	return out, nil
}

// fileRight 每次从本次选账和同一门店的独立授权行核验。
func (e *entrySession) fileRight(action string) bool {
	store, ok := e.access.matchStore(e.input.ObjectId, action)
	return ok && store == e.store
}
