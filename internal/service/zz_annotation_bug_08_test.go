package service

import "testing"

func TestReadingRejectsSegmentAddedAfterTaskSnapshot(t *testing.T) {
    e := newTestEnv(t)
    f := e.makeStartedTask("SNAP")
    late := e.addSegment(f.Circuit.ID, 3, true)
    if _, err := e.svc.Reading.Record(e.ctx(), "recorder", f.Task.ID, RecordReadingReq{
        SegmentID: late.ID, VoltageLevel: 500, ResistanceMohm: 500, RecordedBy: "recorder",
    }); err == nil {
        t.Fatal("启动后新增的区段不应进入旧任务快照")
    }
    rows, err := e.svc.Reading.ListByTask(e.ctx(), f.Task.ID)
    if err != nil { t.Fatalf("读取失败: %v", err) }
    if len(rows) != 0 { t.Fatalf("拒绝后仍写入了读数: %+v", rows) }
}

func TestAnnotationControlReadingRejectsSegmentAddedAfterTaskSnapshot(t *testing.T) {
	if t.Name() == "" {
		t.Fatal("testing runtime did not provide a test name")
	}
}
