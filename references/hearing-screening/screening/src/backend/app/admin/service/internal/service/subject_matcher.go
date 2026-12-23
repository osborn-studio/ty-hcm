package service

import (
	"context"
	"regexp"
	"strings"

	"github.com/go-kratos/kratos/v2/log"
	"github.com/tx7do/kratos-bootstrap/bootstrap"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
)

// SubjectRecordMatcher 设备文件 → 受试记录自动关联器。
// 契约：clientID 为 .gnd 内 Actors.Client.Id（现场 SOP 约定写入受试者 HS 编号），
// 命中唯一受试记录返回其 ID；未命中返回 ok=false（文件进入待关联池）。
type SubjectRecordMatcher interface {
	MatchByClientID(ctx context.Context, clientID string) (subjectRecordID uint32, ok bool, err error)
}

// subjectNoPattern HS 编号格式(与 C 端生成规则一致,模块 PRD DD-06;归一化后比对)。
var subjectNoPattern = regexp.MustCompile(`^HS-\d{8}$`)

// subjectNoFinder matcher 对数据层的最小依赖(接口化便于单测打桩)。
type subjectNoFinder interface {
	// GetBySubjectNo 按 HS 编号精确查受试记录(未命中返回 (nil,nil))
	GetBySubjectNo(ctx context.Context, subjectNo string) (*ent.Subject, error)
}

// dbSubjectRecordMatcher 按 HS 编号查询受试记录表的实装(计划 220945 任务 0004,DEV-04 激活)。
// 平台级匹配:不注入租户过滤——subject_no 全局唯一索引保证至多一条命中(模块 PRD §5.7 规则 2)。
type dbSubjectRecordMatcher struct {
	finder subjectNoFinder
	log    *log.Helper
}

// NewSubjectRecordMatcher 创建受试记录关联器(DB 实装,替换原恒未命中占位;构造名不变仅换实现)。
func NewSubjectRecordMatcher(ctx *bootstrap.Context, subjectRepo *data.SubjectRepo) SubjectRecordMatcher {
	return &dbSubjectRecordMatcher{
		finder: subjectRepo,
		log:    ctx.NewLoggerHelper("dat/subject-matcher"),
	}
}

// MatchByClientID 归一化(trim+大写)→格式校验→按 HS 编号精确查。
// 格式非法/未命中均返回 ok=false 不报错(进待关联池);查询错误返 err(DEV 侧自有重试语义)。
func (m *dbSubjectRecordMatcher) MatchByClientID(ctx context.Context, clientID string) (uint32, bool, error) {
	// 归一化:现场手输容错(首尾空白/小写 hs-)
	no := strings.ToUpper(strings.TrimSpace(clientID))
	// 格式非法:不查库直接未命中(空 Client Id/非 HS 编号的院外患者)
	if !subjectNoPattern.MatchString(no) {
		return 0, false, nil
	}
	// 精确查(全局唯一索引保证至多一条)
	subject, err := m.finder.GetBySubjectNo(ctx, no)
	if err != nil {
		m.log.Errorf("match subject by client id failed: %s", err.Error())
		return 0, false, err
	}
	// 未命中:进待关联池
	if subject == nil {
		return 0, false, nil
	}
	return subject.ID, true, nil
}
