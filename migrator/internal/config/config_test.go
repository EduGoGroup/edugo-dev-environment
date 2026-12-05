package config

import (
	"strings"
	"testing"
)

func TestTargetNeverCarriesThePassword(t *testing.T) {
	cases := map[string]string{
		"postgres://u:secreto-uri@db.test:5432/edugo?sslmode=require":     "db.test:5432/edugo",
		"host=db.test port=5432 user=u password=secreto-dsn dbname=edugo": "(POSTGRES_URI ilegible)",
	}
	for uri, want := range cases {
		t.Setenv("POSTGRES_URI", uri)
		got := Load().Postgres.Target
		if got != want {
			t.Errorf("Target(%q) = %q, esperado %q", uri, got, want)
		}
		if strings.Contains(got, "secreto") {
			t.Errorf("Target filtra la contraseña: %q", got)
		}
	}

	t.Setenv("POSTGRES_URI", "")
	t.Setenv("POSTGRES_HOST", "localhost")
	t.Setenv("POSTGRES_PORT", "5433")
	t.Setenv("POSTGRES_DB", "edugo")
	t.Setenv("POSTGRES_PASSWORD", "secreto-env")
	if got := Load().Postgres.Target; got != "localhost:5433/edugo" {
		t.Errorf("Target = %q", got)
	}
}

func TestResolveSeedLine(t *testing.T) {
	cases := []struct {
		name    string
		flags   SeedFlags
		want    string
		wantErr string
	}{
		{name: "empty is the current line", flags: SeedFlags{}, want: ""},
		{name: "current is the current line", flags: SeedFlags{SeedLine: "current", PlaygroundV2: "base"}, want: ""},
		{name: "next alone", flags: SeedFlags{SeedLine: "next"}, want: SeedLineNext},
		{name: "next with playground", flags: SeedFlags{SeedLine: "next", PlaygroundV2: "base"}, wantErr: "excluyente"},
		{name: "next with on-top", flags: SeedFlags{SeedLine: "next", OnTop: "onboarding"}, wantErr: "excluyente"},
		{name: "next with layer", flags: SeedFlags{SeedLine: "next", SeedUpToLayer: "L0-minimal"}, wantErr: "excluyente"},
		{name: "unknown line", flags: SeedFlags{SeedLine: "beta"}, wantErr: "desconocida"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveSeedLine(tc.flags)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("ResolveSeedLine(%+v) error = %v, esperado que contenga %q", tc.flags, err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResolveSeedLine(%+v) error inesperado: %v", tc.flags, err)
			}
			if got != tc.want {
				t.Errorf("ResolveSeedLine(%+v) = %q, esperado %q", tc.flags, got, tc.want)
			}
		})
	}
}

func TestUseSeedLineNextClearsTheCurrentLineDefaults(t *testing.T) {
	cfg := Load()
	if cfg.PlaygroundV2 != DefaultPlaygroundV2 {
		t.Fatalf("Load().PlaygroundV2 = %q, esperado %q", cfg.PlaygroundV2, DefaultPlaygroundV2)
	}
	cfg.SeedUpToLayer = "L0-minimal"
	cfg.UseSeedLineNext()
	if cfg.SeedLine != SeedLineNext || cfg.PlaygroundV2 != "" || cfg.SeedUpToLayer != "" || !cfg.ForceMigration {
		t.Errorf("UseSeedLineNext dejó %+v", cfg)
	}
}
