// 跨账套镜像只在真实修订、全部明细和独立授权全部有效时形成一组核对决定。
package perstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"go-wind-admin/app/admin/service/internal/data/ent"
	"go-wind-admin/app/admin/service/internal/data/ent/enttest"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmbookorg"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperdocket"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperimportline"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmperreview"
	"go-wind-admin/app/admin/service/internal/data/ent/hcmrevision"
	"go-wind-admin/app/admin/service/internal/flow"
	"go-wind-admin/app/admin/service/internal/localdb"
	"go-wind-admin/app/admin/service/internal/roles"
	"go-wind-admin/pkg/entgo/viewer"
	_ "modernc.org/sqlite"
)

// mirrorFixture14 保存两个真实业务账套的原单、修订、核对和登记组。
type mirrorFixture14 struct {
	test     *testing.T      // 独立子测试
	ctx      context.Context // 合成身份
	db       *ent.Client     // 隔离库
	rows     []MirrorReview  // 本次传入的镜像
	group    int64           // 原批真实登记组
	evidence int             // 预置证据数
	before   []byte          // 办理前修订、审核、明细和证据的完整快照
}

// groupRejections14 定义独立反例，每个场景使用全新合成数据库。
var groupRejections14 = []struct {
	name string                 // 场景
	edit func(*mirrorFixture14) // 仅设置本例的异常条件
	want error                  // 拒绝原因
}{
	{"重复账套", func(f *mirrorFixture14) { f.rows = append(f.rows, f.rows[0]) }, flow.ErrConflict},
	{"缺真实修订", func(f *mirrorFixture14) { f.rows[1].Revision.Revision = 99999 }, flow.ErrConflict},
	{"登记组不符", func(f *mirrorFixture14) { f.rows[1].Revision.Group++ }, flow.ErrConflict},
	{"跨企业镜像", func(f *mirrorFixture14) {
		for i := range f.rows {
			f.rows[i].Revision.Tenant++
		}
	}, flow.ErrForbidden},
	{"预期版本过期", func(f *mirrorFixture14) { f.rows[1].Revision.Expected++ }, flow.ErrConflict},
	{"经办绑定不符", func(f *mirrorFixture14) { f.rows[1].Maker.Binding++ }, flow.ErrForbidden},
	{"核对范围不全", func(f *mirrorFixture14) { f.rows[1].Checker.Areas = f.rows[1].Checker.Areas[:0] }, flow.ErrForbidden},
	{"代理双方回避", func(f *mirrorFixture14) { f.rows[1].Maker.Principal = "employee" }, flow.ErrForbidden},
	{"缺少受理依据", func(f *mirrorFixture14) {
		f.db.HcmRevision.UpdateOneID(f.rows[1].Revision.Revision).ClearFlowRuleID().ClearSubmittedAt().ClearAcceptNo().ExecX(f.ctx)
	}, flow.ErrConflict},
	{"组依据不一致", func(f *mirrorFixture14) {
		f.db.HcmPerReview.Update().Where(hcmperreview.RevisionID(f.rows[1].Revision.Revision)).SetBasisDigest(strings.Repeat("f", 64)).ExecX(f.ctx)
	}, flow.ErrConflict},
	{"已有核对人", func(f *mirrorFixture14) {
		f.db.HcmPerReview.Update().Where(hcmperreview.RevisionID(f.rows[1].Revision.Revision)).SetCheckMemberID(99).ExecX(f.ctx)
	}, flow.ErrConflict},
	{"原经办不符", func(f *mirrorFixture14) {
		f.db.HcmRevision.UpdateOneID(f.rows[1].Revision.Revision).SetOwnerMemberID(99).ExecX(f.ctx)
	}, flow.ErrForbidden},
	{"提交绑定缺失", func(f *mirrorFixture14) {
		f.db.HcmRevision.UpdateOneID(f.rows[1].Revision.Revision).ClearSubmitterBindingID().ExecX(f.ctx)
	}, flow.ErrConflict},
	{"提交绑定不符", func(f *mirrorFixture14) {
		f.db.HcmRevision.UpdateOneID(f.rows[1].Revision.Revision).SetSubmitterBindingID(99).ExecX(f.ctx)
	}, flow.ErrForbidden},
	{"原命令不符", func(f *mirrorFixture14) {
		f.db.HcmPerImportLine.Update().Where(hcmperimportline.RevisionID(f.rows[1].Revision.Revision)).SetCommandID(99999).ExecX(f.ctx)
	}, flow.ErrForbidden},
	{"核对复用原命令", func(f *mirrorFixture14) { f.rows[1].Checker.Command = f.rows[1].Maker.Command }, flow.ErrConflict},
	{"整组漏账套", func(f *mirrorFixture14) { f.rows = f.rows[:1] }, flow.ErrConflict},
	{"借用另账授权", func(f *mirrorFixture14) { f.rows[1].Checker.Areas = f.rows[0].Checker.Areas }, flow.ErrForbidden},
}

// TestPER0014MirrorGroup 全组只写一次共享凭据，任一失权均整组回滚。
func TestPER0014MirrorGroup(t *testing.T) {
	t.Run("全组合格", func(t *testing.T) {
		f := newMirrorFixture14(t)
		proof, err := f.decide(f.rows)
		if err != nil || len(proof) != 64 {
			t.Fatalf("跨账套核对未形成共享凭据 %v", err)
		}
		f.checkCommitted(proof)
	})
	// 每个反例都从完整的合格镜像开始，只破坏一项条件。
	for _, tc := range groupRejections14 {
		t.Run(tc.name, func(t *testing.T) {
			f := newMirrorFixture14(t)
			tc.edit(f)
			f.reject(tc.want)
		})
	}
	t.Run("第二份写入失败", rejectSecondProof14)
}

// TestPER0014MirrorRegistration 只有选定后挂上受理账套真实修订的组才能继续核对。
func TestPER0014MirrorRegistration(t *testing.T) {
	for name, edit := range invalidRegistrations14() {
		t.Run(name, func(t *testing.T) {
			f := newMirrorFixture14(t)
			change := f.db.HcmPerGroup.UpdateOneID(f.group)
			edit(change)
			change.ExecX(f.ctx)
			f.reject(flow.ErrConflict)
		})
	}
	// 已受理组仍可核对待核镜像，不得混同已采用组。
	t.Run("已受理待核", func(t *testing.T) {
		f := newMirrorFixture14(t)
		f.db.HcmPerGroup.UpdateOneID(f.group).SetState("ACCEPTED").ExecX(f.ctx)
		proof, err := f.decide(f.rows)
		if err != nil {
			t.Fatal(err)
		}
		f.checkCommitted(proof)
	})
}

// invalidRegistrations14 分开验证原单、修订和状态，防止一个错误掩盖另一个。
func invalidRegistrations14() map[string]func(*ent.HcmPerGroupUpdateOne) {
	return map[string]func(*ent.HcmPerGroupUpdateOne){
		"原单修订皆空": func(g *ent.HcmPerGroupUpdateOne) { g.ClearCaseID().ClearRevisionID() },
		"缺原单":    func(g *ent.HcmPerGroupUpdateOne) { g.ClearCaseID() },
		"缺修订":    func(g *ent.HcmPerGroupUpdateOne) { g.ClearRevisionID() },
		"原单错挂":   func(g *ent.HcmPerGroupUpdateOne) { g.SetCaseID(999) },
		"修订错挂":   func(g *ent.HcmPerGroupUpdateOne) { g.SetRevisionID(999) },
		// 仅保留原单和修订引用不足以说明登记组仍可办理。
		"未选定":   func(g *ent.HcmPerGroupUpdateOne) { g.SetState("PENDING") },
		"候选未选":  func(g *ent.HcmPerGroupUpdateOne) { g.SetState("ELIGIBLE") },
		"无选定时间": func(g *ent.HcmPerGroupUpdateOne) { g.ClearSelectedAt() },
		"已失败":   func(g *ent.HcmPerGroupUpdateOne) { g.SetState("FAILED") },
		"已采用":   func(g *ent.HcmPerGroupUpdateOne) { g.SetState("APPLIED") },
	}
}

// rejectSecondProof14 让第二镜像的证据插入遇到唯一冲突，首份结果也必须撤销。
func rejectSecondProof14(t *testing.T) {
	f := newMirrorFixture14(t)
	second := f.rows[1]
	// 冲突证据使用另一命令，保证本次核对能通过命令占用检查并真正尝试第二次写入。
	old := f.reviewCommand(f.db.HcmRevision.GetX(f.ctx, second.Revision.Revision), "old-proof")
	f.db.HcmPerEvidence.Create().SetTenantID(1).SetBookID(second.Revision.Book).SetMemberID(30).SetBindingID(40).
		SetActorKey("checker").SetCommandID(old.ID).SetRevisionID(second.Revision.Revision).
		SetEventKey("REVIEW").SetEdition(1).SetBasis([]byte("{}")).SetDigest(strings.Repeat("1", 64)).SaveX(f.ctx)
	f.evidence = 1
	var writes int
	f.db.HcmPerEvidence.Use(countMirrorWrites14(&writes))
	if _, err := f.decide(f.rows); err == nil {
		t.Fatal("第二份证据写入失败仍整组受理")
	}
	if writes != 2 {
		t.Fatalf("未真正尝试写入第二份证据，共写入 %d 次", writes)
	}
	f.checkRolledBack()
}

// countMirrorWrites14 在事务回滚前统计写入尝试，区分预检拒绝和写入后回滚。
func countMirrorWrites14(count *int) ent.Hook {
	return func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			(*count)++
			return next.Mutate(ctx, m)
		})
	}
}

// detailRejections14 定义独立反例，每个场景使用全新合成数据库。
var detailRejections14 = []struct {
	name string                                                    // 场景
	edit func(*testing.T, *mirrorFixture14, *ent.HcmPerImportLine) // 仅设置本例的异常条件
	want error                                                     // 拒绝原因
}{
	{"只有第二条门店越权", func(_ *testing.T, f *mirrorFixture14, _ *ent.HcmPerImportLine) {
		f.rows[0].Maker.Areas = append(f.rows[0].Maker.Areas, MirrorArea{Book: 1, Company: "co1", Store: 4003})
	}, flow.ErrForbidden},
	{"只有第二条经办越权", func(t *testing.T, f *mirrorFixture14, _ *ent.HcmPerImportLine) {
		f.coverChecker(t, 4003)
	}, flow.ErrForbidden},
	{"第二条状态不符", func(t *testing.T, f *mirrorFixture14, line *ent.HcmPerImportLine) {
		f.cover(4003)
		f.db.HcmPerImportLine.UpdateOne(line).SetState("RETURNED").ExecX(f.ctx)
	}, flow.ErrConflict},
	{"第二条审核引用不符", func(t *testing.T, f *mirrorFixture14, line *ent.HcmPerImportLine) {
		f.cover(4003)
		f.db.HcmPerImportLine.UpdateOne(line).SetReviewID(99999).ExecX(f.ctx)
	}, flow.ErrConflict},
	{"第二条命令不符", func(t *testing.T, f *mirrorFixture14, line *ent.HcmPerImportLine) {
		f.cover(4003)
		f.db.HcmPerImportLine.UpdateOne(line).SetCommandID(99999).ExecX(f.ctx)
	}, flow.ErrForbidden},
	{"第二条公司与主单不符", func(t *testing.T, f *mirrorFixture14, line *ent.HcmPerImportLine) {
		f.cover(4003)
		f.db.HcmPerImportLine.UpdateOne(line).SetCompanyKey("other-company").ExecX(f.ctx)
	}, flow.ErrConflict},
}

// TestPER0014MirrorLines 同账套同公司两条门店不同的明细逐条参与核对并一起完成。
func TestPER0014MirrorLines(t *testing.T) {
	t.Run("全部明细一起完成", func(t *testing.T) {
		f := newMirrorFixture14(t)
		f.secondLine(4003)
		f.cover(4003)
		proof, err := f.decide(f.rows)
		if err != nil {
			t.Fatalf("同账套多明细核对失败 %v", err)
		}
		f.checkCommitted(proof)
		f.checkLineBasis(proof)
	})
	t.Run("传入顺序不影响摘要", checkMirrorOrder14)
	rejectDetails14(t)
	rejectEitherLine14(t)
}

// checkMirrorOrder14 账套、行号及授权范围排序只影响输入排列。
func checkMirrorOrder14(t *testing.T) {
	first := newMirrorFixture14(t)
	first.secondLine(4003)
	first.cover(4003)
	want, err := first.decide(first.rows)
	if err != nil {
		t.Fatalf("基准顺序核对失败 %v", err)
	}
	// 第二组事实不变，同时颠倒账套、明细和两方授权的排列。
	second := newMirrorFixture14(t)
	second.secondLine(4003)
	second.cover(4003)
	slices.Reverse(second.rows)
	for i := range second.rows {
		slices.Reverse(second.rows[i].Lines)
		slices.Reverse(second.rows[i].Maker.Areas)
		slices.Reverse(second.rows[i].Checker.Areas)
	}
	got, err := second.decide(second.rows)
	if err != nil || got != want {
		t.Fatalf("传入顺序改变了核对摘要 %v", err)
	}
}

// rejectDetails14 逐一变换第二条明细并倒序复测。
func rejectDetails14(t *testing.T) {
	for _, tc := range detailRejections14 {
		// 无论第二条位于入参首尾，命令、审核和权限异常都应独立拒绝。
		for _, reverse := range []bool{false, true} {
			t.Run(tc.name+"/倒序="+strconv.FormatBool(reverse), func(t *testing.T) {
				f := newMirrorFixture14(t)
				line := f.secondLine(4003)
				tc.edit(t, f, line)
				if reverse {
					slices.Reverse(f.rows[0].Lines)
					slices.Reverse(f.rows)
				}
				f.reject(tc.want)
			})
		}
	}
}

// rejectEitherLine14 无论异常行在库内先后，任一行状态不符都整组拒绝。
func rejectEitherLine14(t *testing.T) {
	for _, rowNo := range []int32{1, 3} {
		t.Run("任意排列状态不符/"+strconv.FormatInt(int64(rowNo), 10), func(t *testing.T) {
			f := newMirrorFixture14(t)
			f.secondLine(4003)
			f.cover(4003)
			f.db.HcmPerImportLine.Update().Where(hcmperimportline.BookID(1), hcmperimportline.RowNo(rowNo)).SetState("RETURNED").ExecX(f.ctx)
			if _, err := f.decide(f.rows); !errors.Is(err, flow.ErrConflict) {
				t.Fatalf("第 %d 行不符时得到 %v", rowNo, err)
			}
			f.checkRolledBack()
		})
	}
}

// reject 同时检查错误类型和事务结束后的全部状态。
func (f *mirrorFixture14) reject(want error) {
	f.t().Helper()
	f.rejectBeforeWrite(want)
	f.checkRolledBack()
}

// rejectBeforeWrite 预检失败不能先写再回滚，已有历史组的决定也须保持原状。
func (f *mirrorFixture14) rejectBeforeWrite(want error) {
	f.t().Helper()
	var writes int
	f.db.Use(countMirrorWrites14(&writes))
	if _, err := f.decide(f.rows); !errors.Is(err, want) {
		f.t().Fatalf("得到 %v，预期 %v", err, want)
	}
	if writes != 0 || !slices.Equal(f.before, f.snapshot()) {
		f.t().Fatalf("拒绝前发生 %d 次写入或原有数据已改变", writes)
	}
}

// TestPER0014MirrorOrigins 第二账套只挂镜像。就算原件与来源账套一起错挂，也必须按原组识别。
func TestPER0014MirrorOrigins(t *testing.T) {
	for name, edit := range originErrors14() {
		t.Run(name, func(t *testing.T) {
			f := newMirrorFixture14(t)
			f.secondLine(4003)
			f.cover(4003)
			edit(f)
			f.reject(flow.ErrConflict)
		})
	}
}

// originErrors14 每项只破坏一个来源关联，另一个账套和单据本身仍保持可核。
func originErrors14() map[string]func(*mirrorFixture14) {
	return map[string]func(*mirrorFixture14){
		"来源与原件同错挂业务账套": func(f *mirrorFixture14) {
			f.db.HcmPerItem.UpdateOneID(2).SetBookID(2).ExecX(f.ctx)
			f.db.HcmPerImportLine.UpdateOneID(2).SetSourceBookID(2).ExecX(f.ctx)
		},
		"原批不符":     func(f *mirrorFixture14) { f.db.HcmPerImportLine.UpdateOneID(3).SetBatchID(9).ExecX(f.ctx) },
		"原行号不符":    func(f *mirrorFixture14) { f.db.HcmPerItem.UpdateOneID(103).SetRowNo(9).ExecX(f.ctx) },
		"来件不符":     func(f *mirrorFixture14) { f.rows[0].Lines[1].Item = 1 },
		"同组明细主体不符": func(f *mirrorFixture14) { f.db.HcmPerImportLine.UpdateOneID(3).SetSubjectKey("other").ExecX(f.ctx) },
		// 即使另一镜像也在本组，受理组仍不得挂它的原单和修订。
		"组挂另一账套修订": func(f *mirrorFixture14) {
			ref := f.rows[1].Revision
			f.db.HcmPerGroup.UpdateOneID(f.group).SetCaseID(ref.Case).SetRevisionID(ref.Revision).ExecX(f.ctx)
		},
		"原单错账套": func(f *mirrorFixture14) { f.db.HcmCase.UpdateOneID(f.rows[0].Revision.Case).SetBookID(3).ExecX(f.ctx) },
	}
}

// TestPER0014MirrorStores 无组织、过期映射与不含下级均不能证明门店归属。
func TestPER0014MirrorStores(t *testing.T) {
	for name, edit := range map[string]func(*mirrorFixture14){
		"无组织版本": func(f *mirrorFixture14) { f.db.HcmOrgVersion.Delete().ExecX(f.ctx) },
		"映射过期": func(f *mirrorFixture14) {
			f.db.HcmBookOrg.Update().Where(hcmbookorg.OrgID(4003)).SetValidUntil(time.Now().Add(-time.Hour)).ExecX(f.ctx)
		},
		"不含下级": func(f *mirrorFixture14) { f.subtree(false) },
	} {
		// 双方已覆盖该店，单独验证账套与门店的有效映射。
		t.Run(name, func(t *testing.T) {
			f := newMirrorFixture14(t)
			f.secondLine(4003)
			f.cover(4003)
			edit(f)
			f.reject(flow.ErrConflict)
		})
	}
	t.Run("有效下级", verifySubtree14)
}

// subtree 以父组织映射替换明细门店的直接映射。
func (f *mirrorFixture14) subtree(include bool) {
	f.db.HcmBookOrg.Update().Where(hcmbookorg.OrgID(4003)).SetOrgID(1).SetIncludeChildren(include).ExecX(f.ctx)
}

// verifySubtree14 包含下级时沿用同一套有效组织树。
func verifySubtree14(t *testing.T) {
	f := newMirrorFixture14(t)
	f.subtree(true)
	f.secondLine(4003)
	f.cover(4003)
	proof, err := f.decide(f.rows)
	if err != nil {
		t.Fatal(err)
	}
	f.checkCommitted(proof)
}

// TestPER0014MirrorCoverage 每一行的接收门店和主单自己的两侧门店都必须由双方同一份授权覆盖。
func TestPER0014MirrorCoverage(t *testing.T) {
	t.Run("明细调入店缺权", func(t *testing.T) {
		f := newMirrorFixture14(t)
		f.rows[0].Lines[0].Areas = append(f.rows[0].Lines[0].Areas, MirrorArea{Book: 1, Company: "co1", Store: 4003})
		f.coverChecker(t, 4003)
		f.reject(flow.ErrForbidden)
	})
	// 调入店来自主单时也须核验，已有的行授权不能替代。
	t.Run("主单另一门店缺权", func(t *testing.T) {
		f := newMirrorFixture14(t)
		f.db.HcmPerDocket.Update().Where(hcmperdocket.BookID(1)).SetOtherOrgID(4003).ExecX(f.ctx)
		f.reject(flow.ErrForbidden)
	})
	t.Run("明细不能代替主单范围", func(t *testing.T) {
		f := newMirrorFixture14(t)
		f.rows[0].Lines[0].Areas[0].Store = 4003
		f.cover(4003)
		f.rows[0].Checker.Areas = f.rows[0].Checker.Areas[1:]
		f.reject(flow.ErrForbidden)
	})
}

// TestPER0014MirrorProof 权限范围不变，单行门店或原件发生变化必须改变摘要。
func TestPER0014MirrorProof(t *testing.T) {
	original := lineProof14(t, 4003, strings.Repeat("f", 64), false)
	if original != lineProof14(t, 4003, strings.Repeat("f", 64), true) {
		t.Fatal("同一行的两侧门店乱序改变了摘要")
	}
	if original == lineProof14(t, 4001, strings.Repeat("f", 64), false) ||
		original == lineProof14(t, 4003, strings.Repeat("a", 64), false) {
		t.Fatal("证据摘要未包含各行的真实范围或原件摘要")
	}
}

// lineProof14 锁内传入与原件相符的单行摘要和调动双方范围，额外授权保持不变。
func lineProof14(t *testing.T, target int64, sum string, reverse bool) string {
	t.Helper()
	f := newMirrorFixture14(t)
	f.cover(4003)
	line := &f.rows[0].Lines[0]
	line.Digest = sum
	f.db.HcmPerItem.UpdateOneID(line.Item).SetDigest(sum).ExecX(f.ctx)
	// 同店只保留原店，跨店追加接收店后再检验排序稳定性。
	if target != 4001 {
		line.Areas = append(line.Areas, MirrorArea{Book: 1, Company: "co1", Store: target})
	}
	if reverse {
		slices.Reverse(line.Areas)
	}
	proof, err := f.decide(f.rows)
	if err != nil {
		t.Fatal(err)
	}
	return proof
}

// TestPER0014MirrorPastAttempt 同一人退组后使用另一尝试键，旧组不进本次核对或写入。
func TestPER0014MirrorPastAttempt(t *testing.T) {
	f := newMirrorFixture14(t)
	other := f.addMirrorLineOf(9, 78)
	old := f.db.HcmPerImportLine.UpdateOne(other).SetGroupID(78).SetAttemptKey("retired").SetState("RETURNED").
		ClearReviewID().ClearCaseID().ClearRevisionID().SaveX(f.ctx)
	proof, err := f.decide(f.rows)
	if err != nil {
		t.Fatal(err)
	}
	f.checkCommitted(proof)
	current := f.db.HcmPerImportLine.GetX(f.ctx, old.ID)
	if current.State != old.State || current.Version != old.Version {
		t.Fatal("回写了另一尝试的历史明细")
	}
}

// setRejections14 定义独立反例，每个场景使用全新合成数据库。
var setRejections14 = []struct {
	name string                             // 场景
	edit func(*testing.T, *mirrorFixture14) // 仅设置本例的异常条件
	want error                              // 拒绝原因
}{
	{"传少一条", func(t *testing.T, f *mirrorFixture14) {
		f.rows[0].Lines = f.rows[0].Lines[:1]
	}, flow.ErrConflict},
	{"未提供门店", func(t *testing.T, f *mirrorFixture14) {
		f.rows[0].Lines[1].Areas = nil
	}, flow.ErrInvalid},
	{"传多一条", func(t *testing.T, f *mirrorFixture14) {
		f.rows[0].Lines = append(f.rows[0].Lines, MirrorLine{Line: 99999, Item: 99999, Digest: strings.Repeat("f", 64),
			Areas: []MirrorArea{{Book: 1, Company: "co1", Store: 4001}}})
	}, flow.ErrConflict},
	{"重复传同一条", func(t *testing.T, f *mirrorFixture14) {
		f.rows[0].Lines = append(f.rows[0].Lines, f.rows[0].Lines[0])
	}, flow.ErrConflict},
	{"摘要不符", func(t *testing.T, f *mirrorFixture14) {
		f.rows[0].Lines[0].Digest = strings.Repeat("e", 64)
	}, flow.ErrConflict},
	{"原件不属于本组", func(t *testing.T, f *mirrorFixture14) {
		other := f.addMirrorLineOf(4, 78)
		f.rows[0].Lines = append(f.rows[0].Lines, f.mirrorLine(other, 4001))
	}, flow.ErrConflict},
	{"原件账套不符", func(t *testing.T, f *mirrorFixture14) {
		f.db.HcmPerItem.UpdateOneID(1).SetBookID(2).ExecX(f.ctx)
	}, flow.ErrConflict},
	{"门店不属于账套", func(t *testing.T, f *mirrorFixture14) {
		f.rows[0].Lines[0].Areas[0].Store = 4002
		f.cover(4002)
	}, flow.ErrConflict},
	{"明细范围账套不符", func(t *testing.T, f *mirrorFixture14) {
		f.rows[0].Lines[0].Areas[0].Book = 2
	}, flow.ErrInvalid},
	{"明细范围公司不符", func(t *testing.T, f *mirrorFixture14) {
		f.rows[0].Lines[0].Areas[0].Company = "other-company"
	}, flow.ErrConflict},
	{"主单门店不属于账套", func(t *testing.T, f *mirrorFixture14) {
		f.db.HcmPerDocket.Update().Where(hcmperdocket.BookID(1)).SetOrgID(4002).ExecX(f.ctx)
		f.cover(4002)
	}, flow.ErrConflict},
	{"attempt_key 下另有遗漏行", func(t *testing.T, f *mirrorFixture14) {
		other := f.addMirrorLineOf(9, 78)
		f.db.HcmPerImportLine.UpdateOne(other).SetGroupID(78).ExecX(f.ctx)
	}, flow.ErrConflict},
	{"组内 attempt_key 不唯一", func(t *testing.T, f *mirrorFixture14) {
		f.db.HcmPerImportLine.UpdateOne(f.lineOf(3)).SetAttemptKey("another").ExecX(f.ctx)
	}, flow.ErrConflict},
}

// TestPER0014MirrorLineSet 传入明细、冻结原件、登记组、尝试键和门店归属任一不符均整组拒绝且不写入。
func TestPER0014MirrorLineSet(t *testing.T) {
	for _, tc := range setRejections14 {
		t.Run(tc.name, func(t *testing.T) {
			f := newMirrorFixture14(t)
			f.secondLine(4003)
			f.cover(4003)
			tc.edit(t, f)
			f.reject(tc.want)
		})
	}
}

// basisLines14 解析证据里按行号排序的逐条明细范围。
type basisLines14 struct {
	Mirrors []struct {
		Ref   MirrorRevision `json:"ref"`
		Lines []struct {
			Line   int64        `json:"line"`
			Item   int64        `json:"item"`
			Digest string       `json:"digest"`
			Areas  []MirrorArea `json:"areas"`
		} `json:"lines"`
	} `json:"mirrors"`
}

// checkLineBasis 证据的依据和摘要覆盖每条明细的行号、原件摘要及范围，不含人员原文。
func (f *mirrorFixture14) checkLineBasis(proof string) {
	f.t().Helper()
	v := f.db.HcmPerReview.Query().Where(hcmperreview.RevisionID(f.rows[0].Revision.Revision)).OnlyX(f.ctx)
	e := f.db.HcmPerEvidence.GetX(f.ctx, *v.ProofID)
	var basis basisLines14
	if err := json.Unmarshal(e.Basis, &basis); err != nil || len(basis.Mirrors) != 2 || len(basis.Mirrors[0].Lines) != 2 || len(basis.Mirrors[1].Lines) != 1 {
		f.t().Fatalf("证据未逐条记录明细 %v", err)
	}
	first, second := basis.Mirrors[0].Lines[0], basis.Mirrors[0].Lines[1]
	if first.Line != 1 || second.Line != 3 || first.Item != 1 || second.Item != 103 || first.Digest != strings.Repeat("f", 64) || len(second.Areas) != 1 ||
		second.Areas[0].Store != 4003 || e.Digest != proof || strings.Contains(string(e.Basis), "employee") {
		f.t().Fatal("证据明细未按行号排序或缺少摘要和范围")
	}
}

// TestPER0014MirrorTime 各账套决定与证据都使用本次事务核权时刻，不能沿用旧水位时间。
func TestPER0014MirrorTime(t *testing.T) {
	f := newMirrorFixture14(t)
	old := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	f.db.HcmTenantGuard.UpdateOneID(1).SetUpdatedAt(old).SaveX(f.ctx)
	before := time.Now().Add(-time.Second)
	proof, err := f.decide(f.rows)
	if err != nil || len(proof) != 64 {
		t.Fatalf("核准失败 %v", err)
	}
	checkMirrorTime14(f, old, before)
}

// checkMirrorTime14 所有账套共用一次数据库核权时刻，落在本次办理区间内且明显晚于旧水位。
func checkMirrorTime14(f *mirrorFixture14, old, before time.Time) {
	f.t().Helper()
	facts := f.readResults()
	at := facts.evidence[f.rows[0].Revision.Revision].CreatedAt
	if !at.After(old) || at.Before(before) || at.After(time.Now().Add(time.Second)) {
		f.t().Fatal("决定或证据没有使用本次事务核权时刻")
	}
	// 全组统一比较同一时刻，防止每账套各自取当前时间。
	for id, r := range facts.revisions {
		v, e := facts.reviews[id], facts.evidence[id]
		if r.DecidedAt == nil || v.DecidedAt == nil || !at.Equal(*r.DecidedAt) || !at.Equal(*v.DecidedAt) ||
			!at.Equal(r.UpdatedAt) || !at.Equal(v.UpdatedAt) || !at.Equal(e.CreatedAt) {
			f.t().Fatal("各账套的决定、更新和证据时刻不一致")
		}
	}
}

// TestPER0014MirrorGroupPostgres 真实驱动下验证共享决定和失权整组回滚。
func TestPER0014MirrorGroupPostgres(t *testing.T) {
	raw := os.Getenv("PLAT_TEST_DSN")
	if raw == "" {
		t.Skip("未配置本机隔离库")
	}
	// 真实约束下分别验证全组落库和第二账套缺权时的回滚。
	for _, failed := range []bool{false, true} {
		t.Run(strconv.FormatBool(failed), func(t *testing.T) {
			f := mirrorPostgres14(t, raw)
			f.secondLine(4003)
			f.cover(4003)
			if failed {
				f.rows[1].Checker.Areas = nil
				f.reject(flow.ErrForbidden)
				return
			}
			f.checkPostgresDecision()
		})
	}
}

// TestPER0014MirrorMissingLine 冻结组多一条原件时，调用方和已保存明细彼此一致也不能核准。
func TestPER0014MirrorMissingLine(t *testing.T) {
	raw := os.Getenv("PLAT_TEST_DSN")
	// 缺少本机隔离库时不尝试连接其他库。
	if raw == "" {
		t.Skip("未配置本机隔离库")
	}
	f := mirrorPostgres14(t, raw)
	// 第三条冻结原件未生成 import_line，原有两账套的核对资料完整。
	f.sourceItem(103, 3, f.group)
	f.reject(flow.ErrConflict)
}

// mirrorPostgres14 为每个子项创建独立随机模式。
func mirrorPostgres14(t *testing.T, raw string) *mirrorFixture14 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	db, err := localdb.OpenTest(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err = db.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	return newMirrorFixture14DB(t, db.Client)
}

// checkPostgresDecision 真库时钟应统一覆盖两份修订、两份审核、证据和三条明细。
func (f *mirrorFixture14) checkPostgresDecision() {
	f.t().Helper()
	old := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	f.db.HcmTenantGuard.UpdateOneID(1).SetUpdatedAt(old).SaveX(f.ctx)
	before := time.Now().Add(-time.Second)
	proof, err := f.decide(f.rows)
	if err != nil || len(proof) != 64 {
		f.t().Fatalf("真实数据库未形成共享决定 %v", err)
	}
	f.checkCommitted(proof)
	f.checkLineBasis(proof)
	checkMirrorTime14(f, old, before)
}

// decide 模拟调用方业务事务，失败必须回滚整个镜像组。
func (f *mirrorFixture14) decide(rows []MirrorReview) (string, error) {
	f.before = f.snapshot()
	tx, err := f.db.Tx(f.ctx)
	if err != nil {
		return "", err
	}
	proof, err := DecideMirrorGroup(f.ctx, tx, roles.Actor{TenantID: 1, UserID: 1}, rows)
	if err != nil {
		if failure := tx.Rollback(); failure != nil {
			f.t().Fatal(failure)
		}
		return "", err
	}
	return proof, tx.Commit()
}

// snapshot 使用业务行完整内容验证回滚，预置的退组状态也必须保持不变。
func (f *mirrorFixture14) snapshot() []byte {
	f.t().Helper()
	raw, err := json.Marshal([]any{
		f.db.HcmPerGroup.Query().Order(ent.Asc("id")).AllX(f.ctx),
		f.db.HcmCommand.Query().Order(ent.Asc("id")).AllX(f.ctx),
		f.db.HcmCase.Query().Order(ent.Asc("id")).AllX(f.ctx),
		f.db.HcmPerDocket.Query().Order(ent.Asc("id")).AllX(f.ctx),
		// 逐表按原号比较，任何账套都不能留下行状态、审核或证据的部分变化。
		f.db.HcmPerImportLine.Query().Order(ent.Asc(hcmperimportline.FieldID)).AllX(f.ctx),
		f.db.HcmRevision.Query().Order(ent.Asc(hcmrevision.FieldID)).AllX(f.ctx),
		f.db.HcmPerReview.Query().Order(ent.Asc(hcmperreview.FieldID)).AllX(f.ctx),
		f.db.HcmPerEvidence.Query().Order(ent.Asc("id")).AllX(f.ctx),
	})
	if err != nil {
		f.t().Fatal(err)
	}
	return raw
}

// mirrorResults14 按真正的镜像修订关联各账套的决定、凭据和原明细。
type mirrorResults14 struct {
	revisions map[int64]*ent.HcmRevision        // 修订
	reviews   map[int64]*ent.HcmPerReview       // 决定
	evidence  map[int64]*ent.HcmPerEvidence     // 核对凭据
	lines     map[int64][]*ent.HcmPerImportLine // 同一修订的全部明细
}

// readResults 批量读取办理后状态，保持不同尝试独立。
func (f *mirrorFixture14) readResults() mirrorResults14 {
	v := mirrorResults14{map[int64]*ent.HcmRevision{}, map[int64]*ent.HcmPerReview{}, map[int64]*ent.HcmPerEvidence{}, map[int64][]*ent.HcmPerImportLine{}}
	for _, r := range f.db.HcmRevision.Query().AllX(f.ctx) {
		v.revisions[r.ID] = r
	}
	for _, r := range f.db.HcmPerReview.Query().AllX(f.ctx) {
		v.reviews[r.RevisionID] = r
	}
	for _, e := range f.db.HcmPerEvidence.Query().AllX(f.ctx) {
		v.evidence[e.RevisionID] = e
	}
	for _, l := range f.db.HcmPerImportLine.Query().Where(hcmperimportline.GroupID(f.group)).AllX(f.ctx) {
		v.lines[*l.RevisionID] = append(v.lines[*l.RevisionID], l)
	}
	return v
}

// checkCommitted 各账套保留自己的修订和证据，但使用同一组核对摘要。
func (f *mirrorFixture14) checkCommitted(proof string) {
	f.t().Helper()
	facts := f.readResults()
	for _, row := range f.rows {
		id := row.Revision.Revision
		r, v, e := facts.revisions[id], facts.reviews[id], facts.evidence[id]
		if r == nil || v == nil || r.ApprovalState != "APPROVED" || r.CurrentStep != nil || v.State != "APPROVED" || v.ProofID == nil {
			f.t().Fatal("镜像修订或核对决定未生效")
		}
		if e == nil || e.ID != *v.ProofID || e.Digest != proof || e.RevisionID != r.ID || e.BookID != r.BookID {
			f.t().Fatal("核对凭据未对应真实镜像")
		}
		// 任意镜像的证据必须能独立还原全组明细。
		if !slices.Equal(e.Basis, facts.evidence[f.rows[0].Revision.Revision].Basis) {
			f.t().Fatal("各镜像未保留同一份核对依据")
		}
		f.checkLines(row, facts.lines[id], e.CreatedAt)
	}
	f.checkOriginalCounts()
}

// checkOriginalCounts 两个账套各自沿用原单、镜像和修订，核对时不得凭空新增。
func (f *mirrorFixture14) checkOriginalCounts() {
	f.t().Helper()
	if f.db.HcmCase.Query().CountX(f.ctx) != 2 || f.db.HcmRevision.Query().CountX(f.ctx) != 2 || f.db.HcmPerDocket.Query().CountX(f.ctx) != 2 {
		f.t().Fatal("核对过程伪造了业务行")
	}
}

// checkLines 同一修订不能少写明细，时间也必须与本次核准一致。
func (f *mirrorFixture14) checkLines(row MirrorReview, lines []*ent.HcmPerImportLine, at time.Time) {
	f.t().Helper()
	if len(lines) != len(row.Lines) {
		f.t().Fatal("镜像没有真实明细")
	}
	for _, line := range lines {
		if line.State != "APPROVED" || !line.UpdatedAt.Equal(at) {
			f.t().Fatalf("明细 %d 未随整组完成", line.ID)
		}
	}
}

// checkRolledBack 失败组不得激活预写资料或留下部分决定。
func (f *mirrorFixture14) checkRolledBack() {
	f.t().Helper()
	if f.db.HcmPerEvidence.Query().CountX(f.ctx) != f.evidence || f.db.HcmPerReview.Query().Where(hcmperreview.StateNEQ("PENDING")).ExistX(f.ctx) ||
		f.db.HcmRevision.Query().Where(hcmrevision.ApprovalStateNEQ("PENDING")).ExistX(f.ctx) ||
		!slices.Equal(f.before, f.snapshot()) {
		f.t().Fatal("失败组留下部分核对结果")
	}
	if f.db.HcmCase.Query().CountX(f.ctx) != 2 || f.db.HcmRevision.Query().CountX(f.ctx) != 2 || f.db.HcmPerDocket.Query().CountX(f.ctx) != 2 {
		f.t().Fatal("失败组伪造了业务行")
	}
}

// t 返回当前测试句柄。
func (f *mirrorFixture14) t() *testing.T { return f.test }

// newMirrorFixture14 使用独立内存库和完整合成关联，不访问其他测试数据。
func newMirrorFixture14(t *testing.T) *mirrorFixture14 {
	t.Helper()
	db, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	client := enttest.NewClient(t, enttest.WithOptions(ent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() { _ = client.Close() })
	return newMirrorFixture14DB(t, client)
}

// newMirrorFixture14DB 在同一组表结构上复用合成镜像， SQLite 与 PostgreSQL 不共享数据。
func newMirrorFixture14DB(t *testing.T, client *ent.Client) *mirrorFixture14 {
	t.Helper()
	ctx := viewer.NewSystemViewerContext(t.Context())
	f := &mirrorFixture14{test: t, ctx: ctx, db: client, group: 77}
	client.User.Create().SetID(1).SetTenantID(1).SetUsername("mirror-user").SetStatus("NORMAL").SaveX(ctx)
	client.User.Create().SetID(2).SetTenantID(1).SetUsername("mirror-checker").SetStatus("NORMAL").SaveX(ctx)
	client.HcmAccountEpoch.Create().SetID(1).SaveX(ctx)
	client.HcmAccountEpoch.Create().SetID(2).SaveX(ctx)
	client.HcmTenantGuard.Create().SetID(1).SetVersion(1).SaveX(ctx)
	// 经办和核对使用不同成员、账号代次与自然人绑定。
	client.Membership.Create().SetID(10).SetTenantID(1).SetUserID(1).SetIsPrimary(true).SetStatus("ACTIVE").SaveX(ctx)
	client.Membership.Create().SetID(30).SetTenantID(1).SetUserID(2).SetIsPrimary(true).SetStatus("ACTIVE").SaveX(ctx)
	client.HcmPersonBinding.Create().SetID(20).SetUserID(1).SetPersonKey("maker").SetEvidenceRef("maker-proof").SetBoundAt(time.Now()).SaveX(ctx)
	client.HcmPersonBinding.Create().SetID(40).SetUserID(2).SetPersonKey("checker").SetEvidenceRef("checker-proof").SetBoundAt(time.Now()).SaveX(ctx)
	for _, book := range []int64{1, 2} {
		client.HcmBook.Create().SetID(book).SetTenantID(1).SetCode("book-" + strconv.FormatInt(book, 10)).SetName("合成账套").SetStatus("ENABLED").SetTimeZone("UTC").SaveX(ctx)
	}
	// 两份业务镜像共用账套 1 的原批、登记组和原件。
	f.addScope14()
	f.addMirror(1)
	f.addMirror(2)
	return f
}

// addScope14 开通根、三家门店的核准版本和账套映射：甲店、丙店属账套 1，乙店属账套 2。
func (f *mirrorFixture14) addScope14() {
	db, ctx := f.db, f.ctx
	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	db.HcmProvision.Create().SetTenantID(1).SetRootOrgID(1).SetInitialBookID(1).SetAdminUserID(1).SetState("ACTIVE").SetKind("GROUP").
		SetTimeZone("UTC").SetCustomerKey("mirror").SetRequestKey("mirror").SetOperator("tester").SetEvidence("合成开通").SetDigest(strings.Repeat("a", 64)).SaveX(ctx)
	// 公司日历、审批生效和账套映射共用起点。
	f.addOrganizations(start)
	for _, link := range []struct{ book, org int64 }{{1, 4001}, {1, 4003}, {2, 4002}} {
		db.HcmBookOrg.Create().SetTenantID(1).SetBookID(link.book).SetOrgID(link.org).SetPurpose("PRIMARY").SetBusiness("HR").
			SetValidFrom(start).SetEvidence("合成范围").ExecX(ctx)
	}
}

// addOrganizations 一棵真实的已核准组织树，三家门店都处于启用状态。
func (f *mirrorFixture14) addOrganizations(start time.Time) {
	db, ctx := f.db, f.ctx
	for _, n := range []struct {
		id     int64  // 稳定编号
		parent int64  // 直属上级
		kind   string // 业务类别
	}{{1, 0, "GROUP"}, {4001, 1, "STORE"}, {4002, 1, "STORE"}, {4003, 1, "STORE"}} {
		name := "门店" + strconv.FormatInt(n.id, 10)
		code := "org-" + strconv.FormatInt(n.id, 10)
		unit := db.OrgUnit.Create().SetID(uint32(n.id)).SetTenantID(1).SetCode(code).SetName(name).SetType("DIVISION")
		node := db.HcmOrgVersion.Create().SetTenantID(1).SetOrgID(n.id).SetKind(n.kind).SetName(name).SetCode(code).SetStatus("ON").
			SetValidFrom(start).SetEffectiveAt(start).SetAppliedAt(start).SetApprovalID("baseline-" + code).SetActorID(1).SetEvidence("合成核准")
		if n.parent > 0 {
			unit.SetParentID(uint32(n.parent))
			node.SetParentID(n.parent)
		}
		unit.ExecX(ctx)
		node.ExecX(ctx)
	}
}

// mirrorLine 调用方为一条真实明细传入的行号、原件摘要和门店范围。
func (f *mirrorFixture14) mirrorLine(line *ent.HcmPerImportLine, store int64) MirrorLine {
	return MirrorLine{Line: line.ID, Item: line.ItemID, Digest: strings.Repeat("f", 64), Areas: []MirrorArea{{Book: line.BookID, Company: line.CompanyKey, Store: store}}}
}

// secondLine 在账套 1 的同一修订上增加同公司、丙店的第二条明细，并随镜像一并传入。
func (f *mirrorFixture14) secondLine(store int64) *ent.HcmPerImportLine {
	line := f.addMirrorLineOf(3, f.group)
	f.rows[0].Lines = append(f.rows[0].Lines, f.mirrorLine(line, store))
	return line
}

// cover 办理和核对双方的单份授权同时覆盖新增门店。
func (f *mirrorFixture14) cover(store int64) {
	f.t().Helper()
	area := MirrorArea{Book: 1, Company: "co1", Store: store}
	f.rows[0].Maker.Areas = append(f.rows[0].Maker.Areas, area)
	f.coverChecker(f.t(), store)
}

// coverChecker 只给核对方补门店，用来证明经办方仍须逐条覆盖。
func (f *mirrorFixture14) coverChecker(t *testing.T, store int64) {
	t.Helper()
	f.rows[0].Checker.Areas = append(f.rows[0].Checker.Areas, MirrorArea{Book: 1, Company: "co1", Store: store})
}

// lineOf 按原行号取出账套 1 的明细。
func (f *mirrorFixture14) lineOf(rowNo int32) *ent.HcmPerImportLine {
	return f.db.HcmPerImportLine.Query().Where(hcmperimportline.BookID(1), hcmperimportline.RowNo(rowNo)).OnlyX(f.ctx)
}

// addMirrorLineOf 在同一真实修订上增加一条独立来源明细，原件落在来源账套的指定登记组，不新增业务原单或修订。
func (f *mirrorFixture14) addMirrorLineOf(rowNo int32, itemGroup int64) *ent.HcmPerImportLine {
	f.test.Helper()
	first := f.lineOf(1)
	item := f.sourceItem(100+int64(rowNo), rowNo, itemGroup)
	return f.db.HcmPerImportLine.Create().SetTenantID(1).SetAttemptKey("attempt").SetSubjectKey(first.SubjectKey).SetCompanyKey(first.CompanyKey).
		SetBatchID(first.BatchID).SetGroupID(f.group).SetItemID(item.ID).SetRowNo(rowNo).SetBookID(first.BookID).SetSourceBookID(item.BookID).
		SetCommandID(*first.CommandID).SetCaseID(*first.CaseID).SetRevisionID(*first.RevisionID).SetReviewID(*first.ReviewID).SetState("PENDING").SaveX(f.ctx)
}

// sourceItem 受理账套 1 保管原文件和组，业务账套 2 只建立镜像引用。
func (f *mirrorFixture14) sourceItem(id int64, rowNo int32, group int64) *ent.HcmPerItem {
	return f.db.HcmPerItem.Create().SetID(id).SetTenantID(1).SetBookID(1).SetGroupID(group).SetSourceSystem("TEST").SetSourceKind("REVIEW").
		SetSourceKey("mirror").SetSourceVersion("1").SetSheetKey("sheet").SetRowNo(rowNo).SetDigest(strings.Repeat("f", 64)).
		SetDataRef("synthetic").SetIssues([]byte("[]")).SaveX(f.ctx)
}

// addMirror 每账套恰有一份真实原单、修订、办理记录和待核事项。
func (f *mirrorFixture14) addMirror(book int64) {
	ctx, db := f.ctx, f.db
	company := "co1"
	if book == 2 {
		company = "co2"
	}
	c, r := f.pendingMirror(book, company)
	// 按受理格式分别覆盖原单对象、修订对象和对应修订号回执。
	maker := f.submitCommand(r, "maker")
	checker := f.reviewCommand(r, "checker")
	review := db.HcmPerReview.Create().SetTenantID(1).SetBookID(book).SetVersion(3).SetMemberID(10).SetBindingID(20).SetActorKey("maker").
		SetCommandID(maker.ID).SetRevisionID(r.ID).SetKind("REVIEW").SetObjectKey("employee").SetBasisDigest(strings.Repeat("d", 64)).SetGeneration(1).SetState("PENDING").SaveX(ctx)
	// 仅受理账套创建批次和登记组。
	if book == 1 {
		f.receiveGroup(c.ID, r.ID, maker.ID)
	}
	f.addReviewInput(review, checker.ID, c.ID, company)
}

// submitCommand 以原单为对象，每次提交回执对应实际修订。
func (f *mirrorFixture14) submitCommand(r *ent.HcmRevision, key string) *ent.HcmCommand {
	return f.db.HcmCommand.Create().SetTenantID(1).SetBookID(r.BookID).SetActorKey("u:1:m:10:b:20").SetActionCode("PER_SUBMIT").
		SetObjectKey("case:" + strconv.FormatInt(r.CaseID, 10)).SetRequestKey(key).SetRequestDigest(strings.Repeat("b", 64)).
		SetTraceID(key).SetOutcome("ACCEPTED").SetResultRef(strconv.FormatInt(r.ID, 10)).SaveX(f.ctx)
}

// reviewCommand 核对命令以真实修订为对象，独立请求可投向同一修订。
func (f *mirrorFixture14) reviewCommand(r *ent.HcmRevision, key string) *ent.HcmCommand {
	id := strconv.FormatInt(r.ID, 10)
	return f.db.HcmCommand.Create().SetTenantID(1).SetBookID(r.BookID).SetActorKey("u:2:m:30:b:40").SetActionCode("PER_REVIEW").
		SetObjectKey("revision:" + id).SetRequestKey(key).SetRequestDigest(strings.Repeat("c", 64)).
		SetTraceID(key).SetOutcome("ACCEPTED").SetResultRef(id).SaveX(f.ctx)
}

// pendingMirror 原单与当前修订在同一笔事务建立。
func (f *mirrorFixture14) pendingMirror(book int64, company string) (*ent.HcmCase, *ent.HcmRevision) {
	ctx, db := f.ctx, f.db
	tx, err := db.Tx(ctx)
	if err != nil {
		f.test.Fatal(err)
	}
	tx.HcmFlowRule.Create().SetID(book).SetTenantID(1).SetBookID(book).SetRuleKey("mirror-rule").SetRevisionNo(1).SetCompanyKey(company).
		SetBusinessCode("PER_REVIEW").SetFormKey("review").SetScopeSpec([]byte(`["` + strconv.FormatInt(4000+book, 10) + `"]`)).
		SetNodes([]byte(`[{"Code":"review","Mode":"PERSON","PersonKey":"checker","Action":"review"}]`)).
		SetValidFrom(time.Now().Add(-time.Hour)).SetValidUntil(time.Now().Add(time.Hour)).SetPublishedAt(time.Now()).SetPublishedBy(1).SaveX(ctx)
	// 原单和当前修订在同一事务创建，提交时校验冻结的受理依据。
	c := tx.HcmCase.Create().SetTenantID(1).SetBookID(book).SetBusinessCode("PER").SetObjectKey("mirror").SetCompanyKey(company).SetCurrentNo(1).SaveX(ctx)
	// 修订和原单使用不同编号，防止把两个引用互换而误过测试。
	r := tx.HcmRevision.Create().SetID(100 + book).SetTenantID(1).SetBookID(book).SetCaseID(c.ID).SetRevisionNo(1).SetOwnerMemberID(10).SetOwnerBindingID(20).
		SetSubjectKey("employee").SetFormKey("review").SetFormVersion("1").SetPayload([]byte("{}")).SetFlowRuleID(book).SetSnapshot([]byte("{}")).
		SetSubmittedAt(time.Now()).SetSubmitterBindingID(20).SetAcceptNo("mirror-accept").SetApprovalState("PENDING").SetCurrentStep(1).SetVersion(3).SaveX(ctx)
	if err = tx.Commit(); err != nil {
		f.test.Fatal(err)
	}
	db.HcmPerDocket.Create().SetTenantID(1).SetBookID(book).SetCaseID(c.ID).SetRootCaseID(c.ID).SetRevisionID(r.ID).SetKind("REVIEW").
		SetSubjectKey("employee").SetCompanyKey(company).SetOrgID(4000 + book).SetOwnerMember(10).SetOwnerBindingID(20).SetStage("REVIEW").
		SetFillMode("NONE").SetFillEpoch(1).SetAllowedFields([]byte("[]")).SetBasisDigest(strings.Repeat("a", 64)).SetForm([]byte("{}")).SaveX(ctx)
	return c, r
}

// receiveGroup 冻结本账套修订，其他账套不额外建组。
func (f *mirrorFixture14) receiveGroup(caseID, revisionID, commandID int64) {
	ctx, db := f.ctx, f.db
	db.HcmPerBatch.Create().SetID(1).SetTenantID(1).SetBookID(1).SetKind("IMPORT").SetOwnerID(1).SetBindingID(20).SetCommandID(commandID).
		SetScopeDigest(strings.Repeat("a", 64)).SetSnapshotVersion(1).SetCriteria([]byte(`{"version":1}`)).SetDigest(strings.Repeat("e", 64)).
		SetState("RECEIVED").SetExpiresAt(time.Now().Add(time.Hour)).SaveX(ctx)
	db.HcmPerGroup.Create().SetID(f.group).SetTenantID(1).SetBookID(1).SetBatchID(1).SetGroupKey("mirror-group").SetDigest(strings.Repeat("e", 64)).
		SetState("SELECTED").SetSelectedAt(time.Now()).SetCaseID(caseID).SetRevisionID(revisionID).SaveX(ctx)
}

// addReviewInput 业务账套只持有本账套命令、修订和审核。
func (f *mirrorFixture14) addReviewInput(review *ent.HcmPerReview, checkerID, caseID int64, company string) {
	ctx, db, book := f.ctx, f.db, review.BookID
	item := f.sourceItem(book, int32(book), f.group)
	line := db.HcmPerImportLine.Create().SetTenantID(1).SetAttemptKey("attempt").SetSubjectKey("employee").SetCompanyKey(company).SetBatchID(1).SetGroupID(f.group).
		SetItemID(item.ID).SetRowNo(item.RowNo).SetBookID(book).SetSourceBookID(item.BookID).SetCommandID(review.CommandID).SetCaseID(caseID).SetRevisionID(review.RevisionID).SetReviewID(review.ID).SetState("PENDING").SaveX(ctx)
	area := MirrorArea{Book: book, Company: company, Store: 4000 + book}
	ref := MirrorRevision{Tenant: 1, Group: f.group, Book: book, Case: caseID, Revision: review.RevisionID, Expected: 3}
	makerAuth := MirrorAuthority{Action: "submit", Basis: "maker-basis", Actor: "maker", Member: 10, Binding: 20, Command: review.CommandID, Areas: []MirrorArea{area}}
	checkerAuth := MirrorAuthority{Action: "check", Basis: "checker-basis", Actor: "checker", Member: 30, Binding: 40, Command: checkerID, Areas: []MirrorArea{area}}
	f.rows = append(f.rows, MirrorReview{Revision: ref, Maker: makerAuth, Checker: checkerAuth, Excluded: []string{"employee", "handler"},
		Lines: []MirrorLine{f.mirrorLine(line, 4000+book)}})
}
