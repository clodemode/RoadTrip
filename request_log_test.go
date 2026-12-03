package main

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
)

// todo: todo-roadtrip-nothing-records-a-visitors-photo-page-hits-a-refused-post-or-the-seconds-a-post-takes-and-fly-keeps-only-the-last-hundred-log-lines
// The request log line carries the status and the milliseconds, and never the query.
func TestRequestLogCarriesStatusAndMilliseconds(t *testing.T) {
	buf := captureLog(t)
	h := logRequests(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusTeapot)
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/photo/12?secret=x", nil))
	if !regexp.MustCompile(`GET /photo/12 418 \d+ms`).MatchString(buf.String()) {
		t.Fatalf("the log line is %q", buf.String())
	}
	if regexp.MustCompile(`secret`).MatchString(buf.String()) {
		t.Fatalf("the log line carries the query: %q", buf.String())
	}
}
