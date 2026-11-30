package verify

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type DetectConfig struct {
	Hosts    []string `json:"hosts"`
	RefRegex string   `json:"ref_regex"`
	Priority int      `json:"priority"`
	ProbeRef string   `json:"probe_ref"`
}

type InputSpec struct {
	Name     string `json:"name"`
	From     string `json:"from"`
	Required bool   `json:"required"`
}

type RequestConfig struct {
	Method     string            `json:"method"`
	URL        string            `json:"url"`
	Headers    map[string]string `json:"headers"`
	TimeoutMS  int               `json:"timeout_ms"`
	Retries    int               `json:"retries"`
	AllowHosts []string          `json:"allow_hosts"`
}

type NotFoundRule struct {
	Contains string `json:"contains"`
	Equals   string `json:"equals"`
	Status   int    `json:"status"`
}

type ResponseConfig struct {
	Kind               string            `json:"kind"`
	NotFound           []NotFoundRule    `json:"not_found"`
	NotFoundConfidence string            `json:"not_found_confidence"`
	Map                map[string]string `json:"map"`
}

type TimeConfig struct {
	Zone      string `json:"zone"`
	Precision string `json:"precision"`
}

type LimitsConfig struct {
	RPS         int `json:"rps"`
	Concurrency int `json:"concurrency"`
}

type FreshnessConfig struct {
	MaxMinutes int `json:"max_minutes"`
}

type VariantConfig struct {
	Detect    DetectConfig    `json:"detect"`
	Inputs    []InputSpec     `json:"inputs"`
	Request   RequestConfig   `json:"request"`
	Response  ResponseConfig  `json:"response"`
	MaskRule  string          `json:"mask_rule"`
	Time      TimeConfig      `json:"time"`
	OCRViable bool            `json:"ocr_viable"`
	Limits    LimitsConfig    `json:"limits"`
	Freshness FreshnessConfig `json:"freshness"`
}

func ParseVariantConfig(raw []byte) (VariantConfig, error) {
	var cfg VariantConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return VariantConfig{}, fmt.Errorf("invalid config json: %w", err)
	}
	if err := ValidateVariantConfig(cfg); err != nil {
		return VariantConfig{}, err
	}
	return cfg, nil
}

func ValidateVariantConfig(cfg VariantConfig) error {
	if len(cfg.Detect.Hosts) == 0 && strings.TrimSpace(cfg.Detect.RefRegex) == "" {
		return fmt.Errorf("detect needs hosts or ref_regex")
	}
	if cfg.Detect.RefRegex != "" {
		if _, err := regexp.Compile(cfg.Detect.RefRegex); err != nil {
			return fmt.Errorf("invalid detect.ref_regex: %w", err)
		}
	}
	if cfg.Detect.Priority < 0 || cfg.Detect.Priority > 1000 {
		return fmt.Errorf("detect.priority out of range")
	}
	if cfg.Detect.ProbeRef != "" && !refValuePattern.MatchString(cfg.Detect.ProbeRef) {
		return fmt.Errorf("invalid detect.probe_ref")
	}
	for _, host := range cfg.Detect.Hosts {
		if err := validateHostPattern(host); err != nil {
			return fmt.Errorf("detect.hosts: %w", err)
		}
	}
	seen := make(map[string]bool)
	for _, input := range cfg.Inputs {
		name := strings.TrimSpace(input.Name)
		if name == "" || !paramNamePattern.MatchString(name) || seen[name] {
			return fmt.Errorf("invalid or duplicate input name %q", name)
		}
		seen[name] = true
		if !inputFromPattern.MatchString(input.From) {
			return fmt.Errorf("invalid input from %q", input.From)
		}
	}
	if err := validateRequest(cfg.Request); err != nil {
		return err
	}
	switch cfg.Response.Kind {
	case "json", "html_labels", "pdf_labels":
	default:
		return fmt.Errorf("unsupported response.kind %q", cfg.Response.Kind)
	}
	if cfg.Response.NotFoundConfidence != "" && cfg.Response.NotFoundConfidence != "definitive" && cfg.Response.NotFoundConfidence != "inconclusive" {
		return fmt.Errorf("invalid response.not_found_confidence")
	}
	for _, rule := range cfg.Response.NotFound {
		if rule.Contains == "" && rule.Equals == "" && rule.Status == 0 {
			return fmt.Errorf("empty not_found rule")
		}
	}
	if err := validateMapPaths(cfg.Response.Map); err != nil {
		return err
	}
	if err := validateMaskRule(cfg.MaskRule); err != nil {
		return err
	}
	if cfg.Time.Zone != "" {
		if _, err := time.LoadLocation(cfg.Time.Zone); err != nil {
			return fmt.Errorf("invalid time.zone: %w", err)
		}
	}
	if cfg.Time.Precision != "" && cfg.Time.Precision != "datetime" && cfg.Time.Precision != "date" {
		return fmt.Errorf("invalid time.precision")
	}
	if cfg.Limits.RPS < 0 || cfg.Limits.RPS > 1000 || cfg.Limits.Concurrency < 0 || cfg.Limits.Concurrency > 64 {
		return fmt.Errorf("limits out of range")
	}
	if cfg.Freshness.MaxMinutes < 0 || cfg.Freshness.MaxMinutes > 10080 {
		return fmt.Errorf("freshness.max_minutes out of range")
	}
	return nil
}

func validateRequest(req RequestConfig) error {
	if req.Method != "GET" && req.Method != "POST" {
		return fmt.Errorf("unsupported request.method %q", req.Method)
	}
	parsed, err := url.Parse(req.URL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return fmt.Errorf("request.url must be an absolute https URL without userinfo")
	}
	if len(req.AllowHosts) == 0 {
		return fmt.Errorf("request.allow_hosts is empty")
	}
	allowed := false
	for _, entry := range req.AllowHosts {
		if err := validateHostPattern(entry); err != nil {
			return fmt.Errorf("request.allow_hosts: %w", err)
		}
		if hostPatternMatches(entry, parsed.Host) {
			allowed = true
		}
	}
	if !allowed {
		return fmt.Errorf("request.url host is not in allow_hosts")
	}
	if req.TimeoutMS < 100 || req.TimeoutMS > 30000 {
		return fmt.Errorf("request.timeout_ms out of range")
	}
	if req.Retries < 0 || req.Retries > 3 {
		return fmt.Errorf("request.retries out of range")
	}
	for key, value := range req.Headers {
		if !headerNamePattern.MatchString(key) {
			return fmt.Errorf("invalid header name")
		}
		if strings.HasPrefix(value, "$secret.") {
			if !secretRefPattern.MatchString(value) {
				return fmt.Errorf("invalid secret reference")
			}
			continue
		}
		if strings.ContainsAny(value, "\r\n") || len(value) > 512 {
			return fmt.Errorf("invalid header value")
		}
	}
	return nil
}

func validateMapPaths(paths map[string]string) error {
	allowed := map[string]bool{
		"amount": true, "currency": true, "payer": true, "payer_acct": true,
		"receiver": true, "receiver_acct": true, "time": true, "reference": true,
		"transaction_type": true, "fee": true, "total_paid": true,
	}
	for key, path := range paths {
		if !allowed[key] || strings.TrimSpace(path) == "" {
			return fmt.Errorf("invalid response.map key %q", key)
		}
		if key != "reference" && !strings.HasPrefix(path, "$.") && !labelPattern.MatchString(path) {
			return fmt.Errorf("invalid response.map path for %q", key)
		}
	}
	return nil
}

func validateMaskRule(rule string) error {
	if rule == "" || rule == "none" {
		return nil
	}
	if keepPattern.MatchString(rule) || lastPattern.MatchString(rule) {
		return nil
	}
	return fmt.Errorf("invalid mask_rule %q", rule)
}

func validateHostPattern(entry string) error {
	host, port, err := splitHostPortPattern(entry)
	if err != nil {
		return err
	}
	if port != "" {
		value, err := strconv.Atoi(port)
		if err != nil || value < 1 || value > 65535 {
			return fmt.Errorf("invalid port in %q", entry)
		}
	}
	if net.ParseIP(host) != nil {
		if !strings.Contains(host, ":") {
			return nil
		}
		return fmt.Errorf("ipv6 hosts are not supported")
	}
	if !hostNamePattern.MatchString(strings.ToLower(host)) {
		return fmt.Errorf("invalid host %q", host)
	}
	return nil
}

func splitHostPortPattern(entry string) (string, string, error) {
	value := strings.ToLower(strings.TrimSpace(entry))
	if value == "" || strings.ContainsAny(value, "/?#@") {
		return "", "", fmt.Errorf("invalid host pattern %q", entry)
	}
	if strings.HasPrefix(value, "[") {
		return "", "", fmt.Errorf("invalid host pattern %q", entry)
	}
	parts := strings.Split(value, ":")
	if len(parts) > 2 {
		return "", "", fmt.Errorf("invalid host pattern %q", entry)
	}
	if len(parts) == 2 {
		return parts[0], parts[1], nil
	}
	return parts[0], "", nil
}

func hostPatternMatches(pattern string, hostport string) bool {
	patternHost, patternPort, err := splitHostPortPattern(pattern)
	if err != nil {
		return false
	}
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
		port = "443"
	}
	if patternPort == "" {
		if port != "" && port != "443" {
			return false
		}
	} else if patternPort != port {
		return false
	}
	return strings.EqualFold(patternHost, host)
}

var (
	paramNamePattern  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	inputFromPattern  = regexp.MustCompile(`^(url\.path\[[0-9]{1,2}\]|url\.query\[[a-zA-Z0-9_-]{1,64}\]|text\.token\[[0-9]{1,3}\]|text\.line\[[0-9]{1,3}\]|text)$`)
	headerNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,63}$`)
	secretRefPattern  = regexp.MustCompile(`^\$secret\.[A-Za-z0-9_.-]{1,64}$`)
	hostNamePattern   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)
	keepPattern       = regexp.MustCompile(`^keep_first[0-9]{1,2}_last[0-9]{1,2}$`)
	lastPattern       = regexp.MustCompile(`^keep_last[0-9]{1,2}$`)
	labelPattern      = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9 _/-]{0,63}$`)
)
