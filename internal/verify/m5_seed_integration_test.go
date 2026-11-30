package verify

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestM5ProviderSeedIntegration(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" || os.Getenv("VERIFY_DB_INTEGRATION") != "1" {
		t.Skip("set VERIFY_DB_INTEGRATION=1 to run against postgres")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}

	expected := map[string]struct {
		Provider string
		Egress   string
		Geo      bool
	}{
		"cbe.current":      {Provider: "cbe", Egress: "default", Geo: false},
		"cbe.legacy_ft":    {Provider: "cbe", Egress: "default", Geo: false},
		"telebirr.current": {Provider: "telebirr", Egress: "et", Geo: true},
		"boa.current":      {Provider: "boa", Egress: "default", Geo: false},
		"dashen.current":   {Provider: "dashen", Egress: "default", Geo: false},
		"awash.current":    {Provider: "awash", Egress: "default", Geo: false},
	}

	rows, err := pool.Query(ctx, `
		SELECT p.code, p.egress, p.geo_restricted, v.variant_code, v.enabled,
		       COALESCE(vv.state, ''), EXISTS(SELECT 1 FROM provider_fixtures f WHERE f.variant_code = v.variant_code)
		FROM provider_variants v
		JOIN providers p ON p.code = v.provider_code
		LEFT JOIN provider_variant_versions vv ON vv.variant_code = v.variant_code AND vv.version = v.active_version
		WHERE v.variant_code = ANY($1)
	`, []string{"cbe.current", "cbe.legacy_ft", "telebirr.current", "boa.current", "dashen.current", "awash.current"})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	defer rows.Close()

	found := map[string]bool{}
	for rows.Next() {
		var provider, egress, variant, state string
		var geo, enabled, hasFixtures bool
		if err := rows.Scan(&provider, &egress, &geo, &variant, &enabled, &state, &hasFixtures); err != nil {
			t.Fatalf("scan: %v", err)
		}
		exp, ok := expected[variant]
		if !ok {
			continue
		}
		found[variant] = true
		if provider != exp.Provider || egress != exp.Egress || geo != exp.Geo {
			t.Fatalf("provider row mismatch for %s: provider=%s egress=%s geo=%v", variant, provider, egress, geo)
		}
		if enabled || hasFixtures {
			t.Fatalf("variant %s must be disabled and have no fixtures, enabled=%v hasFixtures=%v", variant, enabled, hasFixtures)
		}
		if state != "draft" {
			t.Fatalf("variant %s expected draft config, got %q", variant, state)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	for variant := range expected {
		if !found[variant] {
			t.Fatalf("missing seeded variant %s", variant)
		}
	}

	var enabledWithoutFixtures int
	err = pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM provider_variants v
		WHERE v.enabled = true
		  AND v.variant_code IN ('cbe.current','cbe.legacy_ft','telebirr.current','boa.current','dashen.current','awash.current')
		  AND NOT EXISTS (SELECT 1 FROM provider_fixtures f WHERE f.variant_code = v.variant_code)
	`).Scan(&enabledWithoutFixtures)
	if err != nil {
		t.Fatalf("enabled without fixtures: %v", err)
	}
	if enabledWithoutFixtures != 0 {
		t.Fatalf("enabled M5 variants without fixtures: %d", enabledWithoutFixtures)
	}
}
