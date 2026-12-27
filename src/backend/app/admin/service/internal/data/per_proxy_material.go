// 代录只采纳本次命令密封的资料或合件，字段、查重和照片比对共用同一定位。
package data

import (
	"context"
	"fmt"
	"go-wind-admin/app/admin/service/internal/data/ent"
	a "go-wind-admin/app/admin/service/internal/data/ent/hcmperasset"
	u "go-wind-admin/app/admin/service/internal/data/ent/hcmperretention"
	s "go-wind-admin/app/admin/service/internal/data/ent/hcmpersecret"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"maps"
	"slices"
)

// proxySource 代录字段仅能属于本次修订内自己的受控用途。
type proxySource struct {
	field string           // 对应表单叶项
	item  string           // 密文类别
	ref   int64            // 密文编号
	photo *ent.HcmPerAsset // 只有合件需要额外的槽位和版号
}

// associate 为已密封的经办录入重建可核实的来源，不接受外部提供的姓名和识别结果。
func (q EntryReviewCommand) associate(ctx context.Context, tx *ent.Tx, f *materialForm) error {
	if len(q.Values) == 0 {
		return nil
	}
	src, err := q.sources(ctx, tx, f)
	if err != nil {
		return err
	}
	refs, err := q.proxyLinks(ctx, tx, f.row, src)
	if err != nil {
		return err
	}
	return linkProxy(&f.Content, src, refs)
}

// linkProxy 字段与原件各自按稳定顺序换版，沿用本人路径的材料归属和比对逻辑。
func linkProxy(c *FormContent, src map[string]proxySource, refs map[int64]SecretLink) error {
	// 避免修改经办命令的输入草稿。
	m := EntryMaterials{Write: SelfWrite{Values: map[string]int64{}}}
	for _, scope := range slices.Sorted(maps.Keys(src)) {
		x := src[scope]
		link := refs[x.ref]
		if link.Item != x.item {
			return roles.ErrConflict
		}
		if x.photo == nil {
			m.remember(c, x.field, link, scope)
			continue
		}
		// 原件只能按合件自身的密文、序号及版号归位。
		v := per.Original{ID: x.photo.ID, Secret: link.ID, UID: link.UID, Category: x.photo.Category, Edition: x.photo.Edition, Scope: scope}
		c.place(v, x.photo.Seq)
	}
	return nil
}

// sources 整卡使用一份密文，证件号按已有类型改正。切换类型须由代录密封入口核实新类型。
func (q EntryReviewCommand) sources(ctx context.Context, tx *ent.Tx, f *materialForm) (map[string]proxySource, error) {
	v := q.Values
	if v["bank.name"] != v["bank.number"] || v["identity.number"] > 0 && f.Content.Originals.Document == "" {
		return nil, roles.ErrInvalid
	}
	x := proxyPhotos{make(map[int64]string), make(map[string]proxySource)}
	for key, id := range v {
		if err := x.collect(f.row, key, id); err != nil {
			return nil, err
		}
	}
	return x.sources, q.photoSources(ctx, tx, f, x)
}

// collect 只接收字段对应的用途，整卡第二项沿用同一份密文。
func (x proxyPhotos) collect(d *ent.HcmPerDocket, key string, id int64) error {
	if id <= 0 {
		return roles.ErrInvalid
	}
	if key == "bank.number" {
		return nil
	}
	if key == "identity.photo" || key == "bank.photo" {
		if x.keys[id] != "" {
			return roles.ErrInvalid
		}
		x.keys[id] = key
		return nil
	}
	// 预先密封的值只能落入自己的授权字段。
	item := map[string]string{"name": "NAME", "phone": "PHONE", "identity.number": "ID", "bank.name": "CARD", "registration": "PROFILE"}[key]
	if item == "" {
		return roles.ErrInvalid
	}
	x.sources[entryUse(d, 0, key).Scope] = proxySource{field: key, item: item, ref: id}
	return nil
}

// proxyPhotos 只汇集本次更换的材料，其他槽位仍沿用当前版本。
type proxyPhotos struct {
	keys    map[int64]string       // 本次提交的原件号对应的表单项
	sources map[string]proxySource // 同一修订下资料与原件的用途
}

// photoSources 照片要同时核对材料类型、序号和紧邻的下一版。
func (q EntryReviewCommand) photoSources(ctx context.Context, tx *ent.Tx, f *materialForm, x proxyPhotos) error {
	if len(x.keys) == 0 {
		return nil
	}
	rows, err := tx.HcmPerAsset.Query().Where(a.TenantID(q.Tenant), a.IDIn(slices.Sorted(maps.Keys(x.keys))...), a.SupersededAtIsNil()).Order(a.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	if len(rows) != len(x.keys) {
		return roles.ErrConflict
	}
	return x.slots(f, rows)
}

// slots 检查下一版材料与本单已声明的证件类型是否一致。
func (x proxyPhotos) slots(f *materialForm, rows []*ent.HcmPerAsset) error {
	for _, row := range rows {
		p := UploadPlan{Category: row.Category, Sequence: row.Seq, Edition: row.Edition}
		key := x.keys[row.ID]
		if key != photoKey(p) || !f.Content.nextAsset(p) {
			return roles.ErrConflict
		}
		// 每个材料槽位以稳定序号定位，不从输入的文件名推断类型。
		field := fmt.Sprintf("%s/%s/%d", key, p.Category, p.Sequence)
		scope := entryUse(f.row, 0, field).Scope
		x.sources[scope] = proxySource{key, "ASSET", row.SecretID, row}
	}
	return nil
}

// proxyLinks 在同一命令锁内按实际资料载体取得不可变定位。
func (q EntryReviewCommand) proxyLinks(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket, src map[string]proxySource) (map[int64]SecretLink, error) {
	ids := make([]int64, 0, len(src))
	for _, x := range src {
		ids = append(ids, x.ref)
	}
	rows, err := tx.HcmPerSecret.Query().Where(s.TenantID(q.Tenant), s.CaseID(d.CaseID), s.CommandID(q.Command), s.IDIn(ids...),
		s.EraseEpoch(0), s.EraseState("OPEN"), s.CipherNotNil(), s.PurgedAtIsNil()).Order(s.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return nil, err
	}
	if len(rows) != len(src) {
		return nil, roles.ErrConflict
	}
	// 整组同时核验，字段不可串用之前的命令或另一原单的材料。
	links := make(map[int64]SecretLink, len(rows))
	for _, row := range rows {
		links[row.ID] = reference(row).Freeze()
	}
	return links, proxyRetention{src, ids}.validate(ctx, tx, d)
}

// proxyRetention 一项材料只查一次受控用途。
type proxyRetention struct {
	sources map[string]proxySource // 本次使用依据
	ids     []int64                // 密文编号
}

// validate 只认同一核准登记、账套和原单，且用途在提交时仍然有效。
func (v proxyRetention) validate(ctx context.Context, tx *ent.Tx, d *ent.HcmPerDocket) error {
	src, ids := v.sources, v.ids
	rows, err := tx.HcmPerRetention.Query().Where(u.TenantID(d.TenantID), u.BookID(d.BookID), u.CaseID(d.CaseID), u.CompanyKey(d.CompanyKey), u.SubjectKey(d.SubjectKey),
		u.SecretIDIn(ids...), u.ScopeKeyIn(slices.Sorted(maps.Keys(src))...), u.State("OPEN"), u.ClosedAtIsNil()).Order(u.ByID()).ForUpdate().All(ctx)
	if err != nil {
		return err
	}
	if len(rows) != len(src) {
		return roles.ErrConflict
	}
	// 同一原件不能冒充两份不同的业务依据。
	seen := map[int64]bool{}
	for _, row := range rows {
		if src[row.ScopeKey].ref != row.SecretID || seen[row.SecretID] || !usable(row) {
			return roles.ErrConflict
		}
		seen[row.SecretID] = true
		targetGuard(tx, row)
	}
	return nil
}
