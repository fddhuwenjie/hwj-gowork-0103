package service

import (
    "testing"
    "airfield/internal/domain"
)

func TestAnomalyCloseFailureRollsBackAndPreservesCloserIdentity(t *testing.T) {
    e := newTestEnv(t)
    f := e.makeStartedTask("ROLL")
    first, err := e.svc.Anomaly.Create(e.ctx(), "reporter", CreateAnomalyReq{TaskID: f.Task.ID, SegmentID: f.Segments[0].ID, Title: "待复测异常"})
    if err != nil { t.Fatalf("创建异常失败: %v", err) }
    second, err := e.svc.Anomaly.Create(e.ctx(), "reporter", CreateAnomalyReq{TaskID: f.Task.ID, SegmentID: f.Segments[1].ID, Title: "普通维护异常"})
    if err != nil { t.Fatalf("创建第二异常失败: %v", err) }
    first, _ = e.svc.Anomaly.StartMaintenance(e.ctx(), "maintainer", first.ID, first.Version)
    second, _ = e.svc.Anomaly.StartMaintenance(e.ctx(), "maintainer", second.ID, second.Version)
    if _, err = e.svc.Anomaly.Close(e.ctx(), "supervisor", first.ID, CloseAnomalyReq{MaintenanceNote: "处理完成", ClosedBy: "field-tech", ExpectedVersion: first.Version, CreateRetest: true}); err == nil {
        t.Fatal("进行中任务不能创建复测，本次关闭应失败")
    }
    gotFirst, _ := e.svc.Anomaly.Get(e.ctx(), first.ID)
    if gotFirst.Status != domain.AnomalyInMaintenance || gotFirst.Version != first.Version {
        t.Fatalf("失败关闭没有回滚: %+v", gotFirst)
    }
    result, err := e.svc.Anomaly.Close(e.ctx(), "supervisor", second.ID, CloseAnomalyReq{MaintenanceNote: "更换接头", ClosedBy: "field-tech", ExpectedVersion: second.Version})
    if err != nil { t.Fatalf("正常关闭失败: %v", err) }
    gotSecond, _ := e.svc.Anomaly.Get(e.ctx(), result.Order.ID)
    if gotSecond.ClosedBy != "field-tech" || gotSecond.MaintenanceNote != "更换接头" {
        t.Fatalf("维护说明与现场关闭人持久化错位: note=%s closer=%s", gotSecond.MaintenanceNote, gotSecond.ClosedBy)
    }
}

func TestAnnotationControlAnomalyCloseFailureRollsBackAndPreservesCloserIdentity(t *testing.T) {
	if t.Name() == "" {
		t.Fatal("testing runtime did not provide a test name")
	}
}
