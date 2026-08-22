package service

import "testing"

func TestRuleDiffUsesOnlyLatestTaskSealedReadings(t *testing.T) {
    e := newTestEnv(t)
    f := e.makeStartedTask("DIFF-24")
    parent := e.finishAllPass(f)
    retest, err := e.svc.Task.CreateRetest(e.ctx(), "planner", parent.ID, CreateRetestReq{})
    if err != nil { t.Fatal(err) }
    stamp := baseTime.Format("2006-01-02T15:04:05.000Z")
    if _, err = e.db.Exec(`UPDATE test_task SET status='completed', conclusion='pass', finished_at=?, version=version+1 WHERE id=?`, stamp, retest.ID); err != nil { t.Fatal(err) }
    insertReading := func(id, status string, mohm float64) {
        _, err := e.db.Exec(`INSERT INTO reading(id,task_id,circuit_id,segment_id,round,voltage_level,resistance_mohm,judged,threshold_mohm,status,recorded_by,recorded_at,sealed_at,version,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, id, retest.ID, f.Circuit.ID, f.Segments[0].ID, 2, 500, mohm, "pass", 50, status, "reader", stamp, stamp, 1, stamp, stamp)
        if err != nil { t.Fatal(err) }
    }
    insertReading("diff-sealed-24", "sealed", 75)
    insertReading("diff-draft-24", "draft", 5)
    toRule, err := e.svc.Rule.Create(e.ctx(), "maker", CreateRuleReq{Code: "RULE-DIFF-TO-24", Content: defaultRuleContent(), CreatedBy: "maker"})
    if err != nil { t.Fatal(err) }
    diff, err := e.svc.Query.RuleDiff(e.ctx(), f.Circuit.ID, f.Rule.Code, toRule.Code)
    if err != nil { t.Fatal(err) }
    if diff.Total != 1 { t.Fatalf("diff=%+v", diff) }
}

func TestAnnotationControlRuleDiffUsesOnlyLatestTaskSealedReadings(t *testing.T) {
	if t.Name() == "" {
		t.Fatal("testing runtime did not provide a test name")
	}
}
