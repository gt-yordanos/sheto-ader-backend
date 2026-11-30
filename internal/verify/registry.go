package verify

import (
	"context"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type VariantInfo struct {
	Provider       string
	ProviderName   string
	ProviderKind   string
	ProviderStatus string
	Egress         string
	Variant        string
	Generation     string
	Priority       int
	Version        int
	DetectOnly     bool
	RewriteTo      string
	InputModes     []string
	Enabled        bool
	DisabledWhy    string
	HasFixtures    bool
	Config         VariantConfig
}

type RegistrySnapshot struct {
	GeneratedAt time.Time
	Variants    map[string]VariantInfo
	Order       []string
	ByHost      map[string][]string
}

type Registry struct {
	pool    *pgxpool.Pool
	channel string
	poll    time.Duration
	current atomic.Pointer[RegistrySnapshot]
	wg      sync.WaitGroup
}

func NewRegistry(pool *pgxpool.Pool, cfg Config) *Registry {
	r := &Registry{pool: pool, channel: cfg.ConfigChannel, poll: cfg.PollInterval}
	if r.channel == "" {
		r.channel = "sheto_config_changed"
	}
	if r.poll <= 0 {
		r.poll = 30 * time.Second
	}
	r.current.Store(&RegistrySnapshot{
		GeneratedAt: time.Time{},
		Variants:    map[string]VariantInfo{},
		Order:       []string{},
		ByHost:      map[string][]string{},
	})
	return r
}

func (r *Registry) Snapshot() *RegistrySnapshot {
	return r.current.Load()
}

func (r *Registry) Start(ctx context.Context) error {
	if err := r.Refresh(ctx); err != nil {
		return err
	}
	if r.pool == nil {
		return nil
	}
	r.wg.Add(2)
	go func() {
		defer r.wg.Done()
		r.listen(ctx)
	}()
	go func() {
		defer r.wg.Done()
		r.pollLoop(ctx)
	}()
	return nil
}

func (r *Registry) Wait() {
	r.wg.Wait()
}

func (r *Registry) Refresh(ctx context.Context) error {
	if r.pool == nil {
		return nil
	}
	rows, err := r.pool.Query(ctx, `
		SELECT p.code, p.name, p.kind, p.status, p.priority, p.egress,
		       v.variant_code, v.generation, v.detect_only, COALESCE(v.rewrite_to, ''),
		       v.input_modes, v.enabled, v.active_version,
		       COALESCE(vv.config::text, ''), COALESCE(vv.state, ''),
		       EXISTS (SELECT 1 FROM provider_fixtures f WHERE f.variant_code = v.variant_code)
		FROM provider_variants v
		JOIN providers p ON p.code = v.provider_code
		LEFT JOIN provider_variant_versions vv
		  ON vv.variant_code = v.variant_code
		 AND vv.version = v.active_version
		 AND vv.state = 'published'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	variants := make(map[string]VariantInfo)
	for rows.Next() {
		variant, err := scanVariant(rows)
		if err != nil {
			return err
		}
		variants[variant.Variant] = variant
	}
	if err := rows.Err(); err != nil {
		return err
	}
	r.replace(variants)
	return nil
}

func (r *Registry) replace(variants map[string]VariantInfo) {
	order := make([]string, 0, len(variants))
	byHost := make(map[string][]string)
	for code, variant := range variants {
		order = append(order, code)
		for _, host := range variant.Config.Detect.Hosts {
			key, _, err := splitHostPortPattern(host)
			if err != nil {
				continue
			}
			byHost[key] = append(byHost[key], code)
		}
	}
	sort.Slice(order, func(i, j int) bool {
		left, right := variants[order[i]], variants[order[j]]
		if left.Config.Detect.Priority != right.Config.Detect.Priority {
			return left.Config.Detect.Priority < right.Config.Detect.Priority
		}
		return order[i] < order[j]
	})
	for host := range byHost {
		sort.Strings(byHost[host])
	}
	r.current.Store(&RegistrySnapshot{
		GeneratedAt: time.Now().UTC(),
		Variants:    variants,
		Order:       order,
		ByHost:      byHost,
	})
}

func scanVariant(rows pgx.Rows) (VariantInfo, error) {
	var v VariantInfo
	var configRaw string
	var state string
	var modes []string
	err := rows.Scan(&v.Provider, &v.ProviderName, &v.ProviderKind, &v.ProviderStatus, &v.Priority, &v.Egress,
		&v.Variant, &v.Generation, &v.DetectOnly, &v.RewriteTo, &modes, &v.Enabled, &v.Version,
		&configRaw, &state, &v.HasFixtures)
	if err != nil {
		return VariantInfo{}, err
	}
	v.InputModes = modes
	return applyVariantEligibility(v, state, configRaw), nil
}

func applyVariantEligibility(v VariantInfo, state string, configRaw string) VariantInfo {
	enabled := v.Enabled
	v.Enabled = false
	switch v.ProviderStatus {
	case "needs_sample", "disabled", "none", "research", "dev":
		v.DisabledWhy = "provider_status"
	}
	if !v.HasFixtures {
		v.DisabledWhy = "no_fixtures"
	}
	if v.DetectOnly {
		v.DisabledWhy = "detect_only"
	}
	if state != "published" || configRaw == "" {
		v.DisabledWhy = "no_published_config"
	} else {
		cfg, err := ParseVariantConfig([]byte(configRaw))
		if err != nil {
			v.DisabledWhy = "invalid_config"
		} else {
			v.Config = cfg
			v.Priority = cfg.Detect.Priority
		}
	}
	if v.DisabledWhy == "" && enabled {
		v.Enabled = true
	}
	return v
}

func (r *Registry) listen(ctx context.Context) {
	for ctx.Err() == nil {
		conn, err := r.pool.Acquire(ctx)
		if err != nil {
			if sleepCtx(ctx, time.Second) {
				return
			}
			continue
		}
		channel := pgx.Identifier{r.channel}.Sanitize()
		if _, err := conn.Exec(ctx, "LISTEN "+channel); err != nil {
			conn.Release()
			if sleepCtx(ctx, time.Second) {
				return
			}
			continue
		}
		for ctx.Err() == nil {
			if _, err := conn.Conn().WaitForNotification(ctx); err != nil {
				break
			}
			if err := r.Refresh(ctx); err != nil {
				break
			}
		}
		conn.Release()
		if sleepCtx(ctx, time.Second) {
			return
		}
	}
}

func (r *Registry) pollLoop(ctx context.Context) {
	ticker := time.NewTicker(r.poll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = r.Refresh(ctx)
		}
	}
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return true
	case <-timer.C:
		return false
	}
}
