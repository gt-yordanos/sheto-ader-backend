package verify

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	ErrVariantDisabled = errors.New("variant disabled")
	ErrSSRF            = errors.New("request target not allowed")
	ErrRedirect        = errors.New("redirect refused")
	ErrBodyTooLarge    = errors.New("response body too large")
	ErrContentType     = errors.New("content type not allowed")
	ErrBankUnreachable = errors.New("bank unreachable")
	ErrInvalidParam    = errors.New("invalid request parameter")
)

type FetchOptions struct {
	Client          *http.Client
	Transport       http.RoundTripper
	ProxyURL        string
	Resolver        SecretResolver
	MaxBodyBytes    int64
	PDFMaxBodyBytes int64
}

type Fetcher struct {
	client          *http.Client
	etClient        *http.Client
	resolver        SecretResolver
	maxBodyBytes    int64
	pdfMaxBodyBytes int64
}

type FetchResult struct {
	Status             int
	ContentType        string
	Body               []byte
	NotFound           bool
	NotFoundConfidence string
	Duration           time.Duration
}

func NewFetcher(opts FetchOptions) (*Fetcher, error) {
	base := opts.Transport
	if base == nil {
		base = DefaultTransport()
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{
			Transport:     base,
			CheckRedirect: refuseRedirect,
		}
	}
	etClient := client
	if opts.ProxyURL != "" {
		proxy, err := url.Parse(opts.ProxyURL)
		if err != nil || proxy.Scheme == "" || proxy.Host == "" {
			return nil, fmt.Errorf("invalid proxy url")
		}
		transport, ok := base.(*http.Transport)
		if !ok {
			return nil, fmt.Errorf("proxy requires an *http.Transport")
		}
		cloned := transport.Clone()
		cloned.Proxy = http.ProxyURL(proxy)
		etClient = &http.Client{Transport: cloned, CheckRedirect: refuseRedirect}
	}
	maxBody := opts.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = 1 << 20
	}
	pdfMax := opts.PDFMaxBodyBytes
	if pdfMax <= 0 {
		pdfMax = 5 * 1024 * 1024
	}
	return &Fetcher{
		client:          client,
		etClient:        etClient,
		resolver:        opts.Resolver,
		maxBodyBytes:    maxBody,
		pdfMaxBodyBytes: pdfMax,
	}, nil
}

func DefaultTransport() *http.Transport {
	return &http.Transport{
		Proxy: nil,
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: false,
		},
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          64,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
	}
}

func (f *Fetcher) Fetch(ctx context.Context, variant *VariantInfo, params map[string]string) (*FetchResult, error) {
	if variant == nil || !variant.Enabled {
		return nil, ErrVariantDisabled
	}
	cfg := variant.Config
	target, err := buildTarget(cfg.Request.URL, params)
	if err != nil {
		return nil, err
	}
	if err := enforceAllowHosts(target.Host, cfg.Request.AllowHosts); err != nil {
		return nil, err
	}
	headers, err := resolveHeaders(ctx, f.resolver, variant.Provider, cfg.Request.Headers)
	if err != nil {
		return nil, fmt.Errorf("header preparation failed")
	}
	client := f.client
	if variant.Egress == "et" {
		client = f.etClient
	}
	timeout := time.Duration(cfg.Request.TimeoutMS) * time.Millisecond
	limit := f.maxBodyBytes
	if cfg.Response.Kind == "pdf_labels" {
		limit = f.pdfMaxBodyBytes
	}
	started := time.Now()
	var lastErr error
	for attempt := 0; attempt <= cfg.Request.Retries; attempt++ {
		if ctx.Err() != nil {
			return nil, ErrBankUnreachable
		}
		attemptCtx, cancel := context.WithTimeout(ctx, timeout)
		req, err := http.NewRequestWithContext(attemptCtx, cfg.Request.Method, target.String(), http.NoBody)
		if err != nil {
			cancel()
			return nil, ErrSSRF
		}
		for key, value := range headers {
			req.Header.Set(key, value)
		}
		resp, err := client.Do(req)
		if err == nil {
			result, fetchErr := readResponse(resp, limit, cfg)
			cancel()
			if fetchErr == nil {
				result.Duration = time.Since(started)
				return result, nil
			}
			lastErr = fetchErr
		} else {
			cancel()
			lastErr = ErrBankUnreachable
		}
		if attempt < cfg.Request.Retries {
			if sleepCtx(ctx, time.Duration(attempt+1)*100*time.Millisecond) {
				return nil, ErrBankUnreachable
			}
		}
	}
	return nil, lastErr
}

func buildTarget(template string, params map[string]string) (*url.URL, error) {
	if strings.ContainsAny(template, "\r\n") {
		return nil, ErrSSRF
	}
	var buildErr error
	built := placeholderPattern.ReplaceAllStringFunc(template, func(match string) string {
		name := strings.TrimSuffix(strings.TrimPrefix(match, "{"), "}")
		value, ok := params[name]
		if !ok || !paramValuePattern.MatchString(value) {
			buildErr = ErrInvalidParam
			return ""
		}
		return value
	})
	if buildErr != nil {
		return nil, buildErr
	}
	if placeholderPattern.MatchString(built) {
		return nil, ErrInvalidParam
	}
	parsed, err := url.Parse(built)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
		return nil, ErrSSRF
	}
	return parsed, nil
}

func enforceAllowHosts(hostport string, allowHosts []string) error {
	for _, entry := range allowHosts {
		if hostPatternMatches(entry, hostport) {
			return nil
		}
	}
	return ErrSSRF
}

func readResponse(resp *http.Response, limit int64, cfg VariantConfig) (*FetchResult, error) {
	defer func() { _ = resp.Body.Close() }()
	if isRedirectStatus(resp.StatusCode) {
		return nil, ErrRedirect
	}
	if resp.Request != nil && resp.Request.URL != nil {
		if err := enforceAllowHosts(resp.Request.URL.Host, cfg.Request.AllowHosts); err != nil {
			return nil, ErrRedirect
		}
	}
	mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || !contentTypeAllowed(mediaType, cfg.Response.Kind) {
		return nil, ErrContentType
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, ErrBankUnreachable
	}
	if int64(len(data)) > limit {
		return nil, ErrBodyTooLarge
	}
	result := &FetchResult{
		Status:             resp.StatusCode,
		ContentType:        mediaType,
		Body:               data,
		NotFoundConfidence: cfg.Response.NotFoundConfidence,
	}
	if result.NotFoundConfidence == "" {
		result.NotFoundConfidence = "inconclusive"
	}
	if result.Status == http.StatusNotFound {
		result.NotFound = true
	}
	haystack := string(data)
	if len(haystack) > 8192 {
		haystack = haystack[:8192]
	}
	for _, rule := range cfg.Response.NotFound {
		if rule.Status != 0 && rule.Status == result.Status {
			result.NotFound = true
		}
		if rule.Contains != "" && strings.Contains(haystack, rule.Contains) {
			result.NotFound = true
		}
		if rule.Equals != "" && strings.TrimSpace(haystack) == rule.Equals {
			result.NotFound = true
		}
	}
	return result, nil
}

func contentTypeAllowed(mediaType string, kind string) bool {
	switch kind {
	case "json":
		return mediaType == "application/json" || strings.HasSuffix(mediaType, "+json")
	case "html_labels":
		return mediaType == "text/html" || mediaType == "application/xhtml+xml"
	case "pdf_labels":
		return mediaType == "application/pdf"
	default:
		return false
	}
}

func isRedirectStatus(status int) bool {
	return status >= 300 && status < 400
}

func refuseRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

var (
	placeholderPattern = regexp.MustCompile(`\{[a-z][a-z0-9_]{0,39}\}`)
	paramValuePattern  = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
)
