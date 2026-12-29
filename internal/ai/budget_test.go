package ai

import (
	"context"
	"strings"
	"testing"
	"time"

	"anqiong/internal/model"
)

func TestTaskBudgetCtlSoftNudgeAndGrant(t *testing.T) {
	task := &model.Task{Options: model.TaskOptions{
		TimeBudgetSeconds:    2400,
		MaxTimeBudgetSeconds: 3600,
		UnlimitedBudget:      false,
		SoftTokenBudget:      100_000,
		SoftRequestBudget:    80,
		BudgetPoolTotal:      206_440_000,
		BudgetPoolRemaining:  150_000_000,
	}}
	ctl := newTaskBudgetCtl(task)
	if block := ctl.promptBlock(); !strings.Contains(block, "request_budget") || !strings.Contains(block, "不是硬停") {
		t.Fatalf("promptBlock 缺少动态预算说明: %q", block)
	}
	// 软线 80% 触发一次思考提醒，不返回停止信号。
	if note := ctl.checkpoint(80_000, 10, 10*time.Minute, 40*time.Minute); !strings.Contains(note, "request_budget") {
		t.Fatalf("达到软线应给出 request_budget 提醒，got %q", note)
	}
	if note := ctl.checkpoint(81_000, 11, 11*time.Minute, 40*time.Minute); note != "" {
		t.Fatalf("同一软线不应连续重复提醒，got %q", note)
	}
	// 75% 时间提醒并允许申请追加。
	if note := ctl.checkpoint(90_000, 12, 31*time.Minute, 40*time.Minute); !strings.Contains(note, "request_budget") {
		t.Fatalf("75%% 时间线应提醒申请追加，got %q", note)
	}
	granted, err := ctl.grant(15, "已拿到 1/3 flag，下一步验证上传路径")
	if err != nil || granted != 15*time.Minute {
		t.Fatalf("第一次追加应为 15m，got %s err=%v", granted, err)
	}
	if extra := ctl.takeExtraTime(); extra != 15*time.Minute {
		t.Fatalf("pending 追加应被主循环取出，got %s", extra)
	}
	// 上限 60 分钟：基线 40 + 已批 15 = 55，只剩 5 分钟可批。
	granted, err = ctl.grant(30, "仍有未验证攻击面")
	if err != nil || granted != 5*time.Minute {
		t.Fatalf("第二次追加应被单题上限截断为 5m，got %s err=%v", granted, err)
	}
	if _, err := ctl.grant(10, "再试一次"); err == nil {
		t.Fatal("超过单题上限后应拒绝追加")
	}
	if target := ctl.softTokenTarget(); target <= 100_000 {
		t.Fatalf("追加后软 token 提醒线应上调，got %d", target)
	}
}

func TestTaskBudgetCtlUnlimitedNoCap(t *testing.T) {
	task := &model.Task{Options: model.TaskOptions{
		TimeBudgetSeconds:    31 * 60,
		MaxTimeBudgetSeconds: 31 * 60,
		UnlimitedBudget:      true,
		SoftTokenBudget:      2_000_000,
		SoftRequestBudget:    100,
	}}
	ctl := newTaskBudgetCtl(task)
	block := ctl.promptBlock()
	if !strings.Contains(block, "不限额度") || strings.Contains(block, "主动调用 request_budget") {
		t.Fatalf("不限额度模式应说明无硬上限且无需申请，got %q", block)
	}
	if !strings.Contains(block, "31 分钟") || !strings.Contains(block, "避免开启未经验证的长链路") {
		t.Fatalf("不限额度模式应提示赛事剩余时间与收束节奏，got %q", block)
	}
	if note := ctl.checkpoint(10_000_000, 500, 10*time.Minute, 31*time.Minute); note != "" {
		t.Fatalf("未到 75%% 不应发赛事时间提醒，got %q", note)
	}
	note := ctl.checkpoint(10_000_000, 500, 24*time.Minute, 31*time.Minute)
	if !strings.Contains(note, "赛事时间提醒") || !strings.Contains(note, "7 分钟") || strings.Contains(note, "request_budget") {
		t.Fatalf("75%% 应提醒剩余赛事时间且不要求申请预算，got %q", note)
	}
	if again := ctl.checkpoint(10_000_000, 500, 24*time.Minute, 31*time.Minute); again != "" {
		t.Fatalf("同一时间阈值不应重复提醒，got %q", again)
	}
	if note := ctl.checkpoint(10_000_000, 500, 28*time.Minute, 31*time.Minute); !strings.Contains(note, "避免新增长期枚举") {
		t.Fatalf("90%% 应提醒优先沿已验证利用链取 flag，got %q", note)
	}
	if note := ctl.checkpoint(10_000_000, 500, 30*time.Minute, 31*time.Minute); !strings.Contains(note, "即将耗尽") {
		t.Fatalf("95%% 应提醒立即提交已验证候选并收束，got %q", note)
	}
	if _, err := ctl.grant(15, "继续"); err == nil {
		t.Fatal("不限额度模式不应再要求申请追加")
	}
}

func TestEffectiveAITimeBudgetAlignsToHardDeadline(t *testing.T) {
	opts := model.TaskOptions{
		TimeBudgetSeconds:    1860,
		MaxTimeBudgetSeconds: 1980,
		ScheduleSliceSeconds: 1980,
	}
	// 模拟 pace-25：AI 主循环启动前已因扫描/Planner 消耗约 125 秒，外层硬
	// deadline 只剩 1855 秒；软预算必须再扣掉 120 秒收尾缓冲，而不是沿用 1860 秒。
	ctx, cancel := context.WithTimeout(context.Background(), 1855*time.Second)
	defer cancel()
	got := effectiveAITimeBudget(ctx, opts)
	want := 1735 * time.Second
	diff := got - want
	if diff < -2*time.Second || diff > 2*time.Second {
		t.Fatalf("effective time budget = %s, want ~%s", got, want)
	}

	// 外层剩余时间充裕时，不应放大配置里的软预算。
	longCtx, longCancel := context.WithTimeout(context.Background(), 2100*time.Second)
	defer longCancel()
	if got := effectiveAITimeBudget(longCtx, opts); got != 1860*time.Second {
		t.Fatalf("effective time budget should stay at configured soft budget, got %s", got)
	}

	// 没有轮转标记或 context 没有 deadline 时保持原预算语义。
	if got := effectiveAITimeBudget(context.Background(), opts); got != 1860*time.Second {
		t.Fatalf("context without deadline should keep configured budget, got %s", got)
	}
	if got := effectiveAITimeBudget(ctx, model.TaskOptions{TimeBudgetSeconds: 600}); got != 600*time.Second {
		t.Fatalf("non-slice task should keep configured budget, got %s", got)
	}

	// 启动耗时耗尽软预算时返回正向小值，让主循环首轮命中停止分支。
	tinyCtx, tinyCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer tinyCancel()
	if got := effectiveAITimeBudget(tinyCtx, opts); got <= 0 {
		t.Fatalf("expired soft budget must remain positive to trigger stop, got %s", got)
	}
}

func TestTaskBudgetCtlFairRotationSlice(t *testing.T) {
	task := &model.Task{Options: model.TaskOptions{
		TimeBudgetSeconds:    30 * 60,
		MaxTimeBudgetSeconds: 30 * 60,
		UnlimitedBudget:      true,
		ScheduleSliceSeconds: 30 * 60,
		SoftTokenBudget:      2_000_000,
		SoftRequestBudget:    100,
	}}
	ctl := newTaskBudgetCtl(task)
	block := ctl.promptBlock()
	if !strings.Contains(block, "公平轮转") || !strings.Contains(block, "30 分钟") || !strings.Contains(block, "不设 Token") || strings.Contains(block, "主动调用 request_budget") {
		t.Fatalf("轮转时段应说明无额度上限、30 分钟槽位与自动续跑，got %q", block)
	}
	note := ctl.checkpoint(10_000_000, 500, 24*time.Minute, 30*time.Minute)
	if !strings.Contains(note, "公平轮转时段提醒") || !strings.Contains(note, "6 分钟") || !strings.Contains(note, "update_brief") {
		t.Fatalf("75%% 应提醒收束与交接，got %q", note)
	}
	if strings.Contains(note, "request_budget") {
		t.Fatalf("轮转时段不得要求申请预算，got %q", note)
	}
	if again := ctl.checkpoint(10_000_000, 500, 24*time.Minute, 30*time.Minute); again != "" {
		t.Fatalf("同一阈值不应重复提醒，got %q", again)
	}
	if note := ctl.checkpoint(10_000_000, 500, 27*time.Minute+30*time.Second, 30*time.Minute); !strings.Contains(note, "不要开启新链路") || !strings.Contains(note, "update_brief") {
		t.Fatalf("90%% 应提醒先交接再提交，got %q", note)
	}
	if note := ctl.checkpoint(10_000_000, 500, 29*time.Minute, 30*time.Minute); !strings.Contains(note, "update_brief") || !strings.Contains(note, "自动") {
		t.Fatalf("95%% 应提醒立即固化交接并自动续跑，got %q", note)
	}
	if _, err := ctl.grant(15, "继续"); err == nil {
		t.Fatal("不限额度轮转不应要求申请追加")
	}
}
