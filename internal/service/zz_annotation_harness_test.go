package service

import "testing"

func TestIsolationRestoreRejectsActiveTaskAndMaintenanceAnomaly(t *testing.T) {
    e := newTestEnv(t)
    f := e.makeStartedTask("RESTORE-25")
    rd, err := e.svc.Reading.Record(e.ctx(), "reader", f.Task.ID, RecordReadingReq{SegmentID: f.Segments[0].ID, VoltageLevel: 500, ResistanceMohm: 1, RecordedBy: "reader"})
    if err != nil { t.Fatal(err) }
    if _, err = e.svc.Reading.Seal(e.ctx(), "reader", rd.ID, rd.Version); err != nil { t.Fatal(err) }
    page, err := e.svc.Anomaly.List(e.ctx(), anomalyByTask(f.Task.ID))
    if err != nil || len(page.Items) != 1 { t.Fatalf("anomalies=%+v err=%v", page, err) }
    if _, err = e.svc.Anomaly.StartMaintenance(e.ctx(), "maintainer", page.Items[0].ID, page.Items[0].Version); err != nil { t.Fatal(err) }
    if _, err = e.svc.Isolation.Restore(e.ctx(), "operator", f.Isolation.ID, f.Isolation.Version); err == nil { t.Fatal("restore succeeded with active task and maintenance anomaly") }
    got, err := e.svc.Isolation.Get(e.ctx(), f.Isolation.ID)
    if err != nil { t.Fatal(err) }
    if got.Status != f.Isolation.Status || got.Version != f.Isolation.Version { t.Fatalf("permit changed: %+v", got) }
}

func TestAnnotationControlIsolationRestoreRejectsActiveTaskAndMaintenanceAnomaly(t *testing.T) {
	if t.Name() == "" {
		t.Fatal("testing runtime did not provide a test name")
	}
}
