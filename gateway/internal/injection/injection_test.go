package injection

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestVerdicts(t *testing.T) {
	answer := ""
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("%s %s", r.Method, r.Header.Get("Content-Type"))
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	c := &Client{URL: srv.URL}
	for _, tc := range []struct {
		answer string
		status int
		want   Verdict
	}{
		{`{"score": 0.01, "complete": true}`, 200, Clean},
		{`{"score": 0.5, "complete": true}`, 200, Suspected}, // the threshold itself counts
		{`{"score": 0.99, "complete": false}`, 200, Suspected},
		{`{"score": 0.01, "complete": false}`, 200, Partial},
		{`{"complete": true}`, 200, Unavailable}, // no score is no answer
		{`not json`, 200, Unavailable},
		{`{"error": "body too large"}`, 413, Unavailable},
	} {
		answer, status = tc.answer, tc.status
		if got := c.Check(context.Background(), "text"); got.Verdict != tc.want {
			t.Errorf("%d %s: %s (%v), want %s", tc.status, tc.answer, got.Verdict, got.Err, tc.want)
		}
	}
}

func TestUnreachableOrSlowIsUnavailable(t *testing.T) {
	if got := (&Client{URL: "http://127.0.0.1:1/score"}).Check(context.Background(), "x"); got.Verdict != Unavailable || got.Err == nil {
		t.Fatalf("unreachable: %+v", got)
	}
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer slow.Close()
	if got := (&Client{URL: slow.URL, Timeout: 100 * time.Millisecond}).Check(context.Background(), "x"); got.Verdict != Unavailable {
		t.Fatalf("slow: %+v", got)
	}
}
