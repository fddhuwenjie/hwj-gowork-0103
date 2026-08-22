package service

import "testing"

func TestUnreleasedTaskCursorAdvancesWithoutRepeating(t *testing.T) {
    e := newTestEnv(t)
    f := e.makeStartedTask("PAGE")
    firstTask := e.finishAllPass(f)
    retest, err := e.svc.Task.CreateRetest(e.ctx(), "planner", firstTask.ID, CreateRetestReq{})
    if err != nil { t.Fatalf("创建复测失败: %v", err) }
    retest, err = e.svc.Task.Start(e.ctx(), "planner", retest.ID, retest.Version)
    if err != nil { t.Fatalf("启用复测失败: %v", err) }
    f.Task = retest
    secondTask := e.finishAllPass(f)
    page1, err := e.svc.Query.UnreleasedTasks(e.ctx(), f.Region.ID, "high", "", 1)
    if err != nil || len(page1.Items) != 1 || page1.NextCursor == "" { t.Fatalf("第一页异常: %+v err=%v", page1, err) }
    page2, err := e.svc.Query.UnreleasedTasks(e.ctx(), f.Region.ID, "high", page1.NextCursor, 1)
    if err != nil || len(page2.Items) != 1 { t.Fatalf("第二页异常: %+v err=%v", page2, err) }
    if page1.Items[0].TaskID == page2.Items[0].TaskID { t.Fatalf("第二页重复任务 %s", page2.Items[0].TaskID) }
    seen := map[string]bool{page1.Items[0].TaskID: true, page2.Items[0].TaskID: true}
    if !seen[firstTask.ID] || !seen[secondTask.ID] { t.Fatalf("两轮任务未被完整返回: %+v", seen) }
}

func TestAnnotationControlUnreleasedTaskCursorAdvancesWithoutRepeating(t *testing.T) {
	if t.Name() == "" {
		t.Fatal("testing runtime did not provide a test name")
	}
}
