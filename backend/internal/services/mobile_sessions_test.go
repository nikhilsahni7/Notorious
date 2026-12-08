package services

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func waitMobile(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(3 * time.Second):
		t.Fatal("mobile session timed out in test")
	}
}

func TestMobileSessionPublishesDirectRowsAndResumesFailedBatch(t *testing.T) {
	var requests atomic.Int32
	deep := make(chan struct{})
	fail := make(chan struct{})
	svc := mobileTestService(t, func(r *http.Request) (*http.Response, error) {
		step := requests.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		var row string
		switch step {
		case 1:
			row = "direct"
		case 2:
			close(deep)
			<-fail
			row = "direct"
		case 3, 4:
			return mobileReply(t, map[string]any{"timed_out": true}), nil
		case 5:
			row = "linked"
		default:
			t.Errorf("unexpected request %d", step)
		}
		return mobileReply(t, map[string]any{"hits": map[string]any{"total": map[string]any{"value": 1, "relation": "eq"}, "hits": []any{
			map[string]any{"_id": row, "_index": "test", "_source": map[string]string{"oid": row, "id": "test-family"}},
		}}}), nil
	})
	m := NewMobileSessions(svc)
	j, err := m.Begin("a", "test", "9000000001")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Discard(j)
	waitMobile(t, deep)
	if err = j.WaitFirst(context.Background()); err != nil {
		t.Fatal(err)
	}
	p, err := j.Page(0, 100)
	if err != nil || p.State != "running" || p.Total != 1 || p.Results[0].Level != 0 {
		t.Fatalf("first %+v %v", p, err)
	}
	if m.Lookup(j.id, "b", "test") != nil || m.Lookup(j.id, "a", "other") != nil {
		t.Fatal("unscoped session")
	}
	close(fail)
	end := time.Now().Add(time.Second)
	for p.State == "running" && time.Now().Before(end) {
		time.Sleep(time.Millisecond)
		p, err = j.Page(0, 100)
	}
	if err != nil || p.State != "paused" || !p.Partial || p.Total != 1 {
		t.Fatalf("paused %+v %v", p, err)
	}
	j.Continue()
	j.Continue()
	waitMobile(t, j.done)
	p, err = j.Page(1, 1)
	if err != nil || p.State != "complete" || p.Total != 2 || len(p.Results) != 1 || p.Results[0].OID != "linked" || p.Results[0].Level != 1 {
		t.Fatalf("resumed %+v %v", p, err)
	}
	p, err = j.Page(0, 1)
	if err != nil || p.Results[0].OID != "direct" || requests.Load() != 5 {
		t.Fatalf("unstable first page, requests=%d", requests.Load())
	}
}

func TestMobileSessionConfirmedEmptyAndInterruptedEmpty(t *testing.T) {
	for _, interrupted := range []bool{true, false} {
		svc := mobileTestService(t, func(r *http.Request) (*http.Response, error) {
			_, _ = io.Copy(io.Discard, r.Body)
			return mobileReply(t, map[string]any{"timed_out": interrupted, "hits": map[string]any{"total": map[string]any{"value": 0, "relation": "eq"}, "hits": []any{}}}), nil
		})
		m := NewMobileSessions(svc)
		j, err := m.Begin("a", "test", strings.Repeat("9", 10))
		if err != nil {
			t.Fatal(err)
		}
		waitMobile(t, j.first)
		p, err := j.Page(0, 100)
		if err != nil || p.Total != 0 || p.Partial != interrupted || (p.State == "complete") == interrupted {
			t.Fatalf("interrupted=%t: %+v %v", interrupted, p, err)
		}
		m.Discard(j)
		waitMobile(t, j.done)
		if m.Lookup(j.id, "a", "test") != nil {
			t.Fatal("discarded session still available")
		}
	}
}

func TestMobileSessionRecordsDiscardReason(t *testing.T) {
	entered := make(chan struct{})
	var once sync.Once
	svc := mobileTestService(t, func(r *http.Request) (*http.Response, error) {
		once.Do(func() { close(entered) })
		<-r.Context().Done()
		return nil, r.Context().Err()
	})
	manager := NewMobileSessions(svc)
	job, err := manager.Begin("owner", "test", "9000000001")
	if err != nil {
		t.Fatal(err)
	}
	waitMobile(t, entered)
	manager.DiscardWithReason(job, "replaced")
	state, _, _, _, reason := job.MetricsFinal()
	if state != "canceled" || reason != "replaced" {
		t.Fatalf("state=%q reason=%q", state, reason)
	}
}
