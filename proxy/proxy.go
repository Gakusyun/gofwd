package proxy

import (
	"bytes"
	"context"
	"gofwd/cache"
	"gofwd/utils"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Proxy struct {
	target    *url.URL
	cache     *cache.Cache
	logger    *utils.Logger
	transport *http.Transport
}

func NewProxy(targetURL string, c *cache.Cache, logger *utils.Logger) (*Proxy, error) {
	target, err := url.Parse(targetURL)
	if err != nil {
		return nil, err
	}

	return &Proxy{
		target: target,
		cache:  c,
		logger: logger,
		transport: &http.Transport{
			MaxIdleConns:          100,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
		},
	}, nil
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.logger.Debug("Request: %s %s", r.Method, r.URL.String())

	if r.Method == "OPTIONS" {
		p.handleCORS(w, r)
		return
	}

	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		if entry, ok := p.cache.Get(r.URL.String()); ok {
			p.logger.Info("Cache HIT: %s", r.URL.String())
			p.serveFromCache(w, entry)
			return
		}
	}

	p.logger.Info("Cache MISS: %s", r.URL.String())
	p.proxyRequest(w, r)
}

func (p *Proxy) handleCORS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS, HEAD, PATCH")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Accept, X-Requested-With, User-Agent")
	w.Header().Set("Access-Control-Max-Age", "86400")
	w.WriteHeader(http.StatusOK)
}

func (p *Proxy) serveFromCache(w http.ResponseWriter, entry *cache.CacheEntry) {
	for key, values := range entry.Headers {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.Header().Set("X-Cache-Status", "HIT")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.WriteHeader(http.StatusOK)
	w.Write(entry.Content)
}

const maxBodySize = 10 * 1024 * 1024

func (p *Proxy) proxyRequest(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	proxyURL := p.target.ResolveReference(r.URL)

	r.Body = http.MaxBytesReader(w, r.Body, maxBodySize)
	defer r.Body.Close()

	body, err := io.ReadAll(r.Body)
	if err != nil {
		p.logger.Error("Failed to read request body: %v", err)
		http.Error(w, "Request body too large", http.StatusRequestEntityTooLarge)
		return
	}

	proxyReq, err := http.NewRequestWithContext(ctx, r.Method, proxyURL.String(), bytes.NewReader(body))
	if err != nil {
		p.logger.Error("Failed to create proxy request: %v", err)
		http.Error(w, "Failed to create proxy request", http.StatusInternalServerError)
		return
	}

	for key, values := range r.Header {
		if strings.ToLower(key) == "host" {
			continue
		}
		for _, value := range values {
			proxyReq.Header.Add(key, value)
		}
	}

	proxyReq.Host = p.target.Host

	resp, err := p.transport.RoundTrip(proxyReq)
	if err != nil {
		p.logger.Error("Failed to proxy request: %v", err)
		http.Error(w, "Failed to proxy request", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		p.logger.Error("Failed to read response body: %v", err)
		http.Error(w, "Failed to read response body", http.StatusInternalServerError)
		return
	}

	for key, values := range resp.Header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}

	w.Header().Set("X-Cache-Status", "MISS")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	w.WriteHeader(resp.StatusCode)
	w.Write(respBody)

	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && resp.StatusCode == http.StatusOK {
		p.cache.Set(r.URL.String(), respBody, resp.Header.Clone())
		p.logger.Debug("Cached response for: %s", r.URL.String())
	}
}
