package main

import (
	"testing"
	"time"
)

func TestAlertRecoversOnceAndDisclosesOnlyCounts(t *testing.T) {
	st := State{Sources: map[string]Source{"a": {FailureCount: 1}, "b": {FailureCount: 1}}}
	now := time.Now().UTC()
	reconcileIncidents(&st, now)
	reconcileIncidents(&st, now.Add(time.Minute))
	if len(st.Events) != 1 || len(recentIncidents(&st, now)) != 1 || st.Incidents["sync"].Count != 2 {
		t.Fatal("duplicate or missing incident")
	}
	delete(st.Sources, "a")
	delete(st.Sources, "b")
	reconcileIncidents(&st, now.Add(time.Hour))
	if len(st.Events) != 2 || st.Incidents["sync"].Active || len(recentIncidents(&st, now.Add(26*time.Hour))) != 0 {
		t.Fatal("recovery not recorded or expired")
	}
}

func TestSourceRetryIndependentFromScanInterval(t *testing.T) {
	now := time.Now()
	s := Source{Kind: "subscription", Checked: now, RetryAt: now.Add(2 * time.Minute)}
	if sourceDue(s, now, time.Hour) || !sourceDue(s, now.Add(2*time.Minute), time.Hour) {
		t.Fatal("backoff was ignored or delayed by the probe timer")
	}
	s.RetryAt = time.Time{}
	if sourceDue(s, now, time.Hour) || !sourceDue(s, now.Add(time.Hour), time.Hour) {
		t.Fatal("unexpected regular sync")
	}
	s.Kind = "vps"
	if sourceDue(s, now.Add(24*time.Hour), time.Hour) {
		t.Fatal("externally pushed source should not be fetched")
	}
}
