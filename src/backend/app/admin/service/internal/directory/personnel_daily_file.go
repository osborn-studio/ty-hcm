// 文件各阶段均按原账号、原筛选及当前权限重新加载，不缓存授权或明文。
package directory

import (
	"context"
	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/per"
	"go-wind-admin/app/admin/service/internal/roles"
	"slices"
)

// WithDaily 签发、领取与名册共用同一锁内读取。
func (s SelfAccess) WithDaily(vault data.SecretRepo) SelfAccess {
	s.DailySource = func(ctx context.Context, ed roles.Editor) ExportRecheck {
		return func(action string, q per.DailyQuery, fields []string) (ExportProjection, error) {
			x := &rosterSession{workSession: &workSession{Editor: ed, ctx: ctx, subject: s.User}, stores: map[string]bool{}}
			r, err := x.readDay(s, q, vault)
			if err != nil {
				return ExportProjection{}, err
			}
			// 生成和下载先取原工作的交集，增权带来的工作不扩大本次文件授权范围。
			if f, ok := ctx.Value(dailyFileKey{}).(*FrozenRoster); ok {
				r.basis = f.originalBasis(r.basis)
			}
			return r.exportDay(action, q, fields)
		}
	}
	return s
}

// exportDay 文件动作逐一覆盖真实工作所属门店和工资组。
func (r *dailyRead) exportDay(action string, q per.DailyQuery, fields []string) (ExportProjection, error) {
	list, _, err := r.basis.currentList(q)
	if err != nil {
		return ExportProjection{}, err
	}
	scope := r.dailyScope(list)
	var marks []string
	if err = r.exportQualified("export", "export_download", scope, action == "DOWNLOAD"); err != nil {
		return ExportProjection{}, err
	}
	// 文件只保留门店范围的稳定标记。
	for store := range scope.stores {
		marks = append(marks, orgDigest("daily-store", store))
	}
	slices.Sort(marks)
	p := ExportProjection{label: r.labelExport, Quota: r.exportQuota(), Basis: r.basis, Coverage: marks}
	if slices.Contains(fields, "phone") {
		p.phones, err = r.contactSources()
	}
	return p, err
}

// dailyScope 文件动作不能借另一门店或另一个工资组的授权。
func (r *dailyRead) dailyScope(list per.DailyList) exportScope {
	scope := exportScope{span: r.span, stores: map[string]string{}}

	// 先按真实授权和筛选确定代表行，再核对文件动作。
	for _, line := range list.Lines {
		a := r.rows[dailyIdentity(line.Work)]
		store, group := a.Work.Fields["store"], a.Work.Fields["payGroup"]
		if prev, ok := scope.stores[store]; ok && prev != group {
			group = ""
		}
		scope.stores[store] = group
	}
	return scope
}

// dailyFileKey 只在锁内的核权回调内携带原批，不接受外部传值。
type dailyFileKey struct{}

// forDailyFile 先核原单和受理清单，后续重读不得因新代表工作改变门店范围。
func (s SelfAccess) forDailyFile(f *FrozenRoster) SelfAccess {
	source := s.DailySource
	if source != nil {
		s.DailySource = func(ctx context.Context, ed roles.Editor) ExportRecheck {
			return source(context.WithValue(ctx, dailyFileKey{}, f), ed)
		}
	}
	return s
}
