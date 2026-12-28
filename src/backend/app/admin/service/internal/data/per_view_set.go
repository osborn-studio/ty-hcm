// 同意前按同一锁序批量核实当前原件、单人密文和用途，不循环查库。
package data

import (
	"context"
	"encoding/json"
	"maps"
	"time"

	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
)

// viewPiece 仅在当前事务持有服务端核实的元数据。
type viewPiece struct {
	file    per.Original      // 业务清单
	ref     SecretRef         // 当前密文并发版，仅验读时使用
	row     *ent.HcmPerSecret // 所属人员和原单
	version viewVersion       // 资料与用途的有效版
}

// viewVersion 密钥重封不改变原件身份。替换原件或用途必然改变集合。
type viewVersion struct {
	Asset      int64  // 原件行版
	Sequence   int32  // 受控槽位序号
	Use        int64  // 授权事项
	UseVersion int64  // 用途版本
	Size       int64  // 文件长度
	Extension  string // 归单时验真的扩展名
}

// valid 交付前再次解码原始内容。
func (p *viewPiece) valid(body []byte) bool {
	return int64(len(body)) == p.version.Size && per.OriginalBytes(p.version.Extension, body)
}

// viewRows 按当前账套、企业和修订一次加载必看件。
type viewRows struct {
	assets  []*ent.HcmPerAsset     // 未替换原件
	secrets []*ent.HcmPerSecret    // 仅当前已开放的元数据
	uses    []*ent.HcmPerRetention // 逐份当前用途
}

// load 原件和密文按编号稳定锁定，再按冻结的业务顺序生成摘要。
func (f *viewFrame) load(ctx context.Context, guard UseGuard) error {
	rows, err := f.lockFiles(ctx, f.set.Files)
	if err != nil {
		return err
	}
	// 用途判定覆盖混件内其他账套及已到期的份额，再缩到本件授权。
	rows.uses, err = f.nameUseGuard(guard, rows).readable(ctx, f.Tx, rows.links())
	if err != nil {
		return err
	}
	return f.collect(rows)
}

// lockFiles 按单据指定的槽位取原件和密文，统一按编号顺序锁定。
func (f *viewFrame) lockFiles(ctx context.Context, files []per.Original) (viewRows, error) {
	var assets, secrets []int64
	for _, v := range files {
		assets = append(assets, v.ID)
		secrets = append(secrets, v.Secret)
	}
	return f.lockRows(ctx, assets, secrets)
}

// links 只以锁定的密文元数据为依据，不能从请求生成用途判定清单。
func (rows viewRows) links() []SecretLink {
	links := make([]SecretLink, len(rows.secrets))
	for i, row := range rows.secrets {
		links[i] = reference(row).Freeze()
	}
	return links
}

// collect 仅按锁内清单组装，不取其他来源的同名材料。
func (f *viewFrame) collect(rows viewRows) error {
	var versions []viewVersion
	for _, file := range f.set.Files {
		piece, err := rows.resolve(file, f)
		if err != nil {
			return err
		}
		f.pieces = append(f.pieces, piece)
		versions = append(versions, piece.version)
	}
	return f.fingerprint(versions)
}

// lockRows 批量锁本企业的单人副本，再交给 0056 统一核用途。
func (f *viewFrame) lockRows(ctx context.Context, assets, secrets []int64) (viewRows, error) {
	var rows viewRows
	r := f.grant.Route
	files, err := f.HcmPerAsset.Query().Where(a.TenantID(r.Tenant), a.IDIn(assets...), a.SupersededAtIsNil()).Order(a.ByID()).ForUpdate().All(ctx)
	if err != nil || len(files) != len(assets) {
		return rows, errSecret
	}
	rows.assets = files
	// 批量核对密文状态，续传不重新加载明文或密文正文。
	original, err := f.HcmPerSecret.Query().Where(s.TenantID(r.Tenant), s.IDIn(secrets...), s.Item("ASSET"), s.EraseState("OPEN"),
		s.EraseEpoch(0), s.PurgedAtIsNil(), s.CipherNotNil(), s.ObjectKeyIsNil()).Order(s.ByID()).ForUpdate().
		Select(s.FieldID, s.FieldUID, s.FieldTenantID, s.FieldItem, s.FieldVersion, s.FieldCaseID, s.FieldPersonID, s.FieldCommandID).All(ctx)
	if err != nil || len(original) != len(secrets) {
		return rows, errSecret
	}
	rows.secrets = original
	return rows, nil
}

// resolve 原件和密文、类别及用途互相对应，不能从不同原件拼出凭据。
func (rows viewRows) resolve(file per.Original, f *viewFrame) (viewPiece, error) {
	p := viewPiece{file: file}
	for _, row := range rows.secrets {
		if row.ID == file.Secret && row.UID == file.UID && row.CaseID != nil && *row.CaseID == f.grant.Route.Case {
			p.ref = reference(row)
			p.row = row
		}
	}
	// 缺失原件、载体或用途中的任何一项都须拒绝。
	if p.row == nil || !p.matchAsset(rows.assets) || !p.matchUse(rows.uses, f) {
		return viewPiece{}, errSecret
	}
	return p, nil
}

// matchAsset 忽略请求侧文件名，按真实槽位和归单依据复核。
func (p *viewPiece) matchAsset(rows []*ent.HcmPerAsset) bool {
	for _, row := range rows {
		if row.ID != p.file.ID {
			continue
		}
		if row.Edition != p.file.Edition || row.Category != p.file.Category || row.SecretID != p.ref.ID || row.SizeBytes <= 0 || row.SizeBytes > per.MaterialLimit {
			return false
		}
		// 归档资料和用途必须完整吻合，缺项、降级或新增未知内容都拒绝。
		var info map[string]string
		if json.Unmarshal(row.FieldSet, &info) != nil || info["extension"] == "" || !maps.Equal(info, assetFieldSet(row.Category, info["extension"])) {
			return false
		}
		p.version = viewVersion{Asset: row.Version, Sequence: row.Seq, Size: row.SizeBytes, Extension: info["extension"]}
		return row.Seq > 0 && row.Version > 0
	}
	return false
}

// matchUse 一个原件须恰有一份匹配用途，所有必看件共同受最早截止约束。
func (p *viewPiece) matchUse(rows []*ent.HcmPerRetention, f *viewFrame) bool {
	r := f.grant.Route
	for _, row := range rows {
		if row.BookID != r.Book || row.CaseID == nil || *row.CaseID != r.Case || row.SecretID != p.ref.ID || row.ScopeKey != p.file.Scope {
			continue
		}
		if p.version.Use != 0 || !usable(row) || row.Version <= 0 {
			return false
		}
		// 任何一件授权到期就停止整套传送。
		p.version.Use = row.ID
		p.version.UseVersion = row.Version
		f.expire(row.DueAt)
		f.expire(row.UseUntil)
	}
	return p.version.Use > 0
}

// expire 取服务端已有绝对时刻，不推算本地零点。
func (f *viewFrame) expire(at *time.Time) {
	if at != nil && (f.until.IsZero() || at.Before(f.until)) {
		f.until = *at
	}
}

// fingerprint 整套摘要包括步骤、代次、双方资格与绑定、单一来源、字段范围及有序件版。
func (f *viewFrame) fingerprint(versions []viewVersion) error {
	body, err := json.Marshal([]any{f.grant, f.set, versions})
	if err != nil {
		return errSecret
	}
	defer clear(body)
	f.scope, f.digest = f.grant.Scope, sumText(body)
	// 同名核对的集合列留给完整候选组摘要，原件范围仍需随授权一起核对。
	if f.grant.Route.Purpose == "NAME" {
		f.scope, f.digest = f.digest, f.grant.Group
	}
	return nil
}
