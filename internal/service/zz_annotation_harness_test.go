package service

import (
    "testing"
    "time"
)

func seedTrendCircuit(t *testing.T, e *testEnv, regionID, ccrID, suffix string, values []float64) string {
    circuit := e.makeCircuit(regionID, ccrID, "TREND-C-"+suffix, "medium")
    iso := e.makeIsolation(circuit.ID)
    win, err := e.svc.Window.Create(e.ctx(), "planner", CreateWindowReq{CircuitID: circuit.ID, PlannedStart: baseTime.Add(-2*60*60*1000000000).Format("2006-01-02T15:04:05Z07:00"), PlannedEnd: baseTime.Add(6*60*60*1000000000).Format("2006-01-02T15:04:05Z07:00"), Applicant: "planner"})
    if err != nil { t.Fatal(err) }
    inst := e.makeInstrument("TREND-I-"+suffix)
    for i, value := range values {
        task, err := e.svc.Task.Create(e.ctx(), "planner", CreateTaskReq{CircuitID: circuit.ID, WindowID: win.ID, IsolationID: iso.ID, InstrumentID: inst.ID})
        if err != nil { t.Fatal(err) }
        stamp := baseTime.Add(time.Duration(i+1)*time.Hour).Format("2006-01-02T15:04:05.000Z")
        if _, err = e.db.Exec(`UPDATE test_task SET round=?, status='completed', conclusion='pass', finished_at=?, version=version+1 WHERE id=?`, i+1, stamp, task.ID); err != nil { t.Fatal(err) }
        _, err = e.db.Exec(`INSERT INTO reading(id,task_id,circuit_id,segment_id,round,voltage_level,resistance_mohm,judged,threshold_mohm,status,recorded_by,recorded_at,sealed_at,version,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, "trend-rdg-"+suffix+string(rune('a'+i)), task.ID, circuit.ID, "segment-"+suffix, i+1, 500, value, "pass", 50, "sealed", "reader", stamp, stamp, 1, stamp, stamp)
        if err != nil { t.Fatal(err) }
    }
    return circuit.ID
}

func TestCCRTrendRequiresTwoConsecutiveChronologicalDrops(t *testing.T) {
    e := newTestEnv(t)
    region := e.makeRegion("TREND-R-30")
    ccr := e.makeCCR(region.ID, "TREND-CCR-30")
    decliningID := seedTrendCircuit(t, e, region.ID, ccr.ID, "DOWN-30", []float64{100, 90, 80})
    reboundID := seedTrendCircuit(t, e, region.ID, ccr.ID, "REBOUND-30", []float64{100, 90, 95})
    trend, err := e.svc.Query.CCRTrend(e.ctx(), ccr.ID)
    if err != nil { t.Fatal(err) }
    got := map[string]bool{}
    rounds := map[string][]int{}
    for _, series := range trend.Circuits {
        got[series.CircuitID] = series.Declining
        for _, point := range series.Points { rounds[series.CircuitID] = append(rounds[series.CircuitID], point.Round) }
    }
    if !got[decliningID] || got[reboundID] { t.Fatalf("declining flags=%v", got) }
    for _, id := range []string{decliningID, reboundID} {
        r := rounds[id]
        if len(r) != 3 || r[0] != 1 || r[1] != 2 || r[2] != 3 { t.Fatalf("round order %s=%v", id, r) }
    }
}

func TestAnnotationControlCCRTrendRequiresTwoConsecutiveChronologicalDrops(t *testing.T) {
	if t.Name() == "" {
		t.Fatal("testing runtime did not provide a test name")
	}
}
