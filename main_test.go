package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRate(t *testing.T) {
	g, _ := newGateway([]string{"http://localhost:8081"}, 1, 2, "least-connections")
	n := time.Now()
	if !g.allow("a", n) || !g.allow("a", n) || g.allow("a", n) || !g.allow("a", n.Add(time.Second)) {
		t.Fatal("token bucket")
	}
}
func TestFailover(t *testing.T) {
	a := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("a")) }))
	b := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("b")) }))
	defer b.Close()
	g, _ := newGateway([]string{a.URL, b.URL}, 100, 100, "least-connections")
	g.probe()
	g.backends[0].Active.Store(10)
	if g.pick() != g.backends[1] {
		t.Fatal("least connections")
	}
	a.Close()
	g.probe()
	r := httptest.NewRecorder()
	g.serve(r, httptest.NewRequest("GET", "/hello", nil))
	if r.Code != 200 || r.Body.String() != "b" {
		t.Fatal(r.Code, r.Body.String())
	}
	if g.backends[0].Healthy.Load() {
		t.Fatal("unhealthy")
	}
	b.Close()
	g.probe()
	r = httptest.NewRecorder()
	g.serve(r, httptest.NewRequest("GET", "/hello", nil))
	if r.Code != 503 {
		t.Fatal(r.Code)
	}
}
func TestInvalid(t *testing.T) {
	if _, e := newGateway([]string{"file:///etc/passwd"}, 1, 1, "round-robin"); e == nil {
		t.Fatal("invalid URL accepted")
	}
}
