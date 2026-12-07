package outputdump

import (
	"strings"
	"testing"
)

func TestFrameReportKeepsHandoffOutOfPublicQuestionAndAnswer(t *testing.T) {
	request := "分析帧耗时\n本次操作记录（场景信息）：应用启动。\n只打开以下 Trace 裁片，每侧最多一份。\n目标 Trace 裁片：target.ftrace\n\n目标帧 callback：线程号 12，时间范围 [100, 200) ns。\n### 预分析根因\n- 内部交接记录"
	answer := "布局阶段运行 8 ms，比参考帧多 2 ms。"
	body := BuildBody(Args{Language: "zh", Request: request, Answer: answer})
	if strings.Contains(body, "预分析") || strings.Contains(body, "内部交接") ||
		!strings.Contains(body, "应用启动") || !strings.Contains(body, answer) {
		t.Fatalf("incorrect public report: %s", body)
	}
}
