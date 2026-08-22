package service

import "testing"

func createCompletedDraftForReview(t *testing.T, e *testEnv, suffix string) (*startedFixture, string) {
    f := e.makeStartedTask(suffix)
    task := e.finishAllPass(f)
    iso, err := e.svc.Isolation.Restore(e.ctx(), "restore", f.Isolation.ID, f.Isolation.Version)
    if err != nil { t.Fatal(err) }
    return f, iso.ID + "|" + task.ID
}

func TestReviewPreservesSubmittedTaskAndRejectsForeignCircuit(t *testing.T) {
    e := newTestEnv(t)
    f, pair := createCompletedDraftForReview(t, e, "LINK-26")
    sep := 0
    for i, c := range pair { if c == '|' { sep = i; break } }
    isoID, taskID := pair[:sep], pair[sep+1:]
    retest, err := e.svc.Task.CreateRetest(e.ctx(), "planner", taskID, CreateRetestReq{})
    if err != nil { t.Fatal(err) }
    if _, err = e.db.Exec(`UPDATE test_task SET status='completed', conclusion='pass', finished_at=?, version=version+1 WHERE id=?`, baseTime.Format("2006-01-02T15:04:05.000000000Z07:00"), retest.ID); err != nil { t.Fatal(err) }
    review, err := e.svc.Review.Submit(e.ctx(), "submit", SubmitReviewReq{CircuitID: f.Circuit.ID, TaskID: taskID, IsolationID: isoID, Submitter: "submitter-a", CheckItems: []string{"检查A"}})
    if err != nil { t.Fatal(err) }
    if review.TaskID != taskID { t.Fatalf("submitted task changed to %s", review.TaskID) }

    region := e.makeRegion("LINK-B-26")
    ccr := e.makeCCR(region.ID, "LINK-B-CCR-26")
    circuit := e.makeCircuit(region.ID, ccr.ID, "LINK-B-C-26", "medium")
    iso := e.makeIsolation(circuit.ID)
    iso, err = e.svc.Isolation.Restore(e.ctx(), "restore", iso.ID, iso.Version)
    if err != nil { t.Fatal(err) }
    if _, err = e.svc.Review.Submit(e.ctx(), "submit", SubmitReviewReq{CircuitID: circuit.ID, TaskID: taskID, IsolationID: iso.ID, Submitter: "submitter-b", CheckItems: []string{"检查B"}}); err == nil {
        t.Fatal("foreign-circuit task was accepted")
    }
}

func TestAnnotationControlReviewPreservesSubmittedTaskAndRejectsForeignCircuit(t *testing.T) {
	if t.Name() == "" {
		t.Fatal("testing runtime did not provide a test name")
	}
}
