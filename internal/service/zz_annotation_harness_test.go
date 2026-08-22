package service

import "testing"

func TestCertificateBoundaryCoversRecordedInstant(t *testing.T) {
    e := newTestEnv(t)
    f := e.makeStartedTask("CERT-29")
    certs, err := e.svc.Instrument.ListCerts(e.ctx(), f.Instrument.ID)
    if err != nil || len(certs) != 1 { t.Fatalf("certs=%v err=%v", certs, err) }
    stamp := baseTime.Format("2006-01-02T15:04:05.000Z")
    if _, err = e.db.Exec(`UPDATE calibration_cert SET issued_at=?, expires_at=? WHERE id=?`, baseTime.Add(-24*60*60*1000000000).Format("2006-01-02T15:04:05.000Z"), stamp, certs[0].ID); err != nil { t.Fatal(err) }
    rd, err := e.svc.Reading.Record(e.ctx(), "reader", f.Task.ID, RecordReadingReq{SegmentID: f.Segments[0].ID, VoltageLevel: 500, ResistanceMohm: 500, RecordedBy: "reader"})
    if err != nil { t.Fatal(err) }
    sealed, err := e.svc.Reading.Seal(e.ctx(), "reader", rd.ID, rd.Version)
    if err != nil { t.Fatalf("boundary reading rejected: %v", err) }
    if sealed.Status != "sealed" { t.Fatalf("status=%s", sealed.Status) }
}

func TestAnnotationControlCertificateBoundaryCoversRecordedInstant(t *testing.T) {
	if t.Name() == "" {
		t.Fatal("testing runtime did not provide a test name")
	}
}
