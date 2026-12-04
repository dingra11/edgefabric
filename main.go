package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Backend struct {
	URL      *url.URL
	Active   atomic.Int64
	Total    atomic.Int64
	Failures atomic.Int64
	Healthy  atomic.Bool
	proxy    *httputil.ReverseProxy
}
type Bucket struct {
	tokens float64
	last   time.Time
}
type Gateway struct {
	backends           []*Backend
	mu                 sync.Mutex
	buckets            map[string]Bucket
	rate, burst        float64
	requests, rejected atomic.Int64
	transport          *http.Transport
	policy             string
}

func newGateway(raw []string, rate, burst float64, policy string) (*Gateway, error) {
	if rate <= 0 || burst < 1 {
		return nil, errors.New("invalid rate")
	}
	g := &Gateway{buckets: map[string]Bucket{}, rate: rate, burst: burst, policy: policy, transport: &http.Transport{DialContext: (&net.Dialer{Timeout: 2 * time.Second, KeepAlive: 30 * time.Second}).DialContext, MaxIdleConns: 128, MaxIdleConnsPerHost: 32, IdleConnTimeout: 60 * time.Second, ResponseHeaderTimeout: 5 * time.Second, ForceAttemptHTTP2: true}}
	for _, s := range raw {
		u, e := url.Parse(s)
		if e != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return nil, errors.New("invalid upstream")
		}
		b := &Backend{URL: u}
		b.Healthy.Store(true)
		b.proxy = &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(b.URL); r.SetXForwarded() }, Transport: g.transport, ErrorHandler: func(w http.ResponseWriter, r *http.Request, e error) {
			b.Failures.Add(1)
			b.Healthy.Store(false)
			http.Error(w, "upstream unavailable", 502)
		}}
		g.backends = append(g.backends, b)
	}
	if len(g.backends) == 0 {
		return nil, errors.New("no backends")
	}
	return g, nil
}
func (g *Gateway) allow(ip string, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	b, ok := g.buckets[ip]
	if !ok {
		if len(g.buckets) >= 10000 {
			for k, v := range g.buckets {
				if now.Sub(v.last) > time.Minute {
					delete(g.buckets, k)
				}
			}
			if len(g.buckets) >= 10000 {
				return false
			}
		}
		b = Bucket{g.burst, now}
	}
	b.tokens = min(g.burst, b.tokens+max(0, now.Sub(b.last).Seconds())*g.rate)
	b.last = now
	ok = b.tokens >= 1
	if ok {
		b.tokens--
	}
	g.buckets[ip] = b
	return ok
}
func (g *Gateway) pick() *Backend {
	var best *Backend
	start := int(g.requests.Load() % int64(len(g.backends)))
	for i := 0; i < len(g.backends); i++ {
		b := g.backends[(start+i)%len(g.backends)]
		if !b.Healthy.Load() {
			continue
		}
		if g.policy == "round-robin" {
			return b
		}
		if best == nil || b.Active.Load() < best.Active.Load() {
			best = b
		}
	}
	return best
}
func (g *Gateway) serve(w http.ResponseWriter, r *http.Request) {
	g.requests.Add(1)
	ip, _, e := net.SplitHostPort(r.RemoteAddr)
	if e != nil {
		ip = r.RemoteAddr
	}
	if !g.allow(ip, time.Now()) {
		g.rejected.Add(1)
		w.Header().Set("Retry-After", "1")
		http.Error(w, "rate limit", 429)
		return
	}
	b := g.pick()
	if b == nil {
		http.Error(w, "no healthy upstream", 503)
		return
	}
	b.Active.Add(1)
	defer b.Active.Add(-1)
	b.Total.Add(1)
	w.Header().Set("X-Edge-Upstream", b.URL.Host)
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	b.proxy.ServeHTTP(w, r)
}
func (g *Gateway) probe() {
	c := &http.Client{Timeout: time.Second, CheckRedirect: func(r *http.Request, v []*http.Request) error { return http.ErrUseLastResponse }}
	for _, b := range g.backends {
		u := *b.URL
		u.Path = "/health"
		u.RawQuery = ""
		r, e := c.Get(u.String())
		ok := e == nil && r.StatusCode >= 200 && r.StatusCode < 300
		if r != nil {
			r.Body.Close()
		}
		b.Healthy.Store(ok)
	}
}
func (g *Gateway) status(w http.ResponseWriter, r *http.Request) {
	rows := []map[string]any{}
	for _, b := range g.backends {
		rows = append(rows, map[string]any{"url": b.URL.String(), "healthy": b.Healthy.Load(), "active": b.Active.Load(), "requests": b.Total.Load(), "failures": b.Failures.Load()})
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"requests": g.requests.Load(), "rejected": g.rejected.Load(), "policy": g.policy, "backends": rows})
}
func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
func main() {
	if os.Getenv("MODE") == "upstream" {
		m := http.NewServeMux()
		m.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "ok") })
		m.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]string{"node": env("NAME", "origin"), "path": r.URL.Path})
		})
		log.Fatal(http.ListenAndServe(env("ADDR", ":8081"), m))
	}
	g, e := newGateway(strings.Split(env("UPSTREAMS", "http://127.0.0.1:8081,http://127.0.0.1:8082"), ","), 20, 40, env("POLICY", "least-connections"))
	if e != nil {
		log.Fatal(e)
	}
	g.probe()
	go func() {
		for range time.Tick(2 * time.Second) {
			g.probe()
		}
	}()
	m := http.NewServeMux()
	m.HandleFunc("/api/status", g.status)
	m.Handle("/proxy/", http.StripPrefix("/proxy", http.HandlerFunc(g.serve)))
	m.Handle("/", http.FileServer(http.Dir("web")))
	s := &http.Server{Addr: env("ADDR", "127.0.0.1:8080"), Handler: m, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second}
	if os.Getenv("TLS_CERT") != "" {
		log.Fatal(s.ListenAndServeTLS(os.Getenv("TLS_CERT"), os.Getenv("TLS_KEY")))
	}
	log.Fatal(s.ListenAndServe())
}
