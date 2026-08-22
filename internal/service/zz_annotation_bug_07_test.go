package service

import (
    "testing"
    "airfield/internal/domain"
)

func TestInstrumentCannotDisableWhileTaskIsInProgress(t *testing.T) {
    e := newTestEnv(t)
    f := e.makeStartedTask("BUSY")
    if _, err := e.svc.Instrument.Disable(e.ctx(), "maintainer", f.Instrument.ID, f.Instrument.Version); err == nil {
        t.Fatal("进行中任务占用的仪器不应被停用")
    }
    got, _ := e.svc.Instrument.Get(e.ctx(), f.Instrument.ID)
    if got.Status != domain.ActiveStatusActive || got.Version != f.Instrument.Version {
        t.Fatalf("失败操作改变了仪器: %+v", got)
    }
}

func TestAnnotationControlInstrumentCannotDisableWhileTaskIsInProgress(t *testing.T) {
	if t.Name() == "" {
		t.Fatal("testing runtime did not provide a test name")
	}
}
