// 改期锁内事实向 service 判定层传递，不在 directory 复制业务规则。
package directory

import (
	"time"

	"go-wind-admin/app/admin/service/internal/data"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/orgfacts"
)

// RescheduleWork 是一次企业锁和原单锁内的完整改期依据。
type RescheduleWork struct {
	source          *approvalTicket                        // 原单实际读取权限
	NumberWaiting   bool                                   // 原单暂缺号额或号段待核
	NumberExhausted bool                                   // 原单需要新号且已核尽
	Root            *data.RescheduleRoot                   // 原单、已批修订、执行和指令
	State           VerifyState                            // b36e 锁内核验读取结果
	Actor           flow.Actor                             // 当前实际办理人
	Epoch           int64                                  // 当前账号代次
	Authority       string                                 // 本次完整授权摘要
	Handle          bool                                   // 现经办的 entry/submit 资格
	Arrival         bool                                   // 到岗人的 arrival(flow=submit) 资格
	Original        bool                                   // 证件原件查看资格
	Role            string                                 // HR 或 STORE
	Zone            string                                 // 原单业务时区
	Now             time.Time                              // 服务器业务时刻
	Aliases         map[string]string                      // 企业核准归属
	Locks           []*ent.HcmPerPeriodLock                // 与执行读取一致的未撤销锁期
	Fact            *ent.HcmPerArrival                     // 最近一次实到事实
	Issue           bool                                   // 现场异议尚未排除
	Inspection      *ent.HcmPerArrival                     // 最近一次本人亲验
	Employment      string                                 // 原批准用工类型
	priorTrial      string                                 // 改期前有效试用末日
	ProbationEnd    string                                 // 原批准试用止日
	NoProbation     bool                                   // 原批准明确无试用
	Vacancy         func(orgfacts.Period) ([]string, bool) // 0033 同套锁内只读试算
	Recheck         *data.DateExpiryRecord                 // 当前新日已有的有效证件重核
}
