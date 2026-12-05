package config

import (
	"fmt"
	"net/url"
	"os"
)

// PostgresConfig contiene la configuración de conexión a PostgreSQL.
type PostgresConfig struct {
	ConnStr string // Connection string listo para database/sql
	User    string // Usuario (para logs y operaciones DROP/GRANT)
	// Target describe el destino como host:puerto/bd, sin credenciales. Es lo
	// único que se puede imprimir: ConnStr lleva la contraseña.
	Target string
}

// DefaultPlaygroundV2 es el fixture de datos que se siembra cuando el migrador
// corre sin flags de seed (p.ej. `make docker-recreate`). MP-09 F1: el default
// pasó de `demo` a `playground_v2/base`.
const DefaultPlaygroundV2 = "base"

// Config contiene toda la configuración del migrator leída desde variables de entorno.
type Config struct {
	// Flags de control de ejecución
	ForceMigration bool
	SeedUpToLayer  string // Aplicar system seed hasta esta capa (vacío = todas)
	PlaygroundV2   string // Si se setea, aplica el playground v2 tras ApplySystem. Default = base.
	SeedLine       string // Línea de seed: vacío = la de hoy; SeedLineNext = la línea nueva (seeds/next).
	StatusOnly     bool

	// Configuración de bases de datos
	Postgres PostgresConfig
}

// Load carga la configuración completa desde variables de entorno.
// Es el único lugar donde se leen variables de entorno en el migrator.
// Nota: SeedUpToLayer y los playgrounds se resuelven en cmd/main.go después de
// parsear flags. Sin flags, el default es sembrar el fixture playground_v2/base
// (MP-09 F1).
func Load() Config {
	return Config{
		ForceMigration: os.Getenv("FORCE_MIGRATION") == "true",
		PlaygroundV2:   DefaultPlaygroundV2,
		StatusOnly:     os.Getenv("STATUS_ONLY") == "true",
		Postgres:       loadPostgresConfig(),
	}
}

// Líneas de seed que acepta el flag -seed-line.
const (
	SeedLineCurrent = "current"
	SeedLineNext    = "next"
)

// SeedFlags son los flags de seed tal como llegan de la línea de comandos.
type SeedFlags struct {
	SeedLine      string
	PlaygroundV2  string
	OnTop         string
	SeedUpToLayer string
}

// ResolveSeedLine valida -seed-line contra los demás flags de seed y devuelve la
// línea normalizada: "" para la de hoy (flag vacío o "current") y SeedLineNext
// para la nueva, que excluye -playground-v2, -on-top y -seed-up-to-layer.
func ResolveSeedLine(f SeedFlags) (string, error) {
	switch f.SeedLine {
	case "", SeedLineCurrent:
		return "", nil
	case SeedLineNext:
		if f.PlaygroundV2 != "" || f.OnTop != "" || f.SeedUpToLayer != "" {
			return "", fmt.Errorf("-seed-line=%s es excluyente con -playground-v2, -on-top y -seed-up-to-layer", SeedLineNext)
		}
		return SeedLineNext, nil
	default:
		return "", fmt.Errorf("-seed-line desconocida %q (válidas: %s, %s)", f.SeedLine, SeedLineCurrent, SeedLineNext)
	}
}

// UseSeedLineNext deja la configuración lista para sembrar la línea nueva: sin
// mundo de playground_v2 ni capa de system, y forzando la recreación (la línea
// asume una base limpia, como los playgrounds v2).
func (c *Config) UseSeedLineNext() {
	c.SeedLine = SeedLineNext
	c.PlaygroundV2 = ""
	c.SeedUpToLayer = ""
	c.ForceMigration = true
}

func loadPostgresConfig() PostgresConfig {
	if uri := os.Getenv("POSTGRES_URI"); uri != "" {
		user := os.Getenv("POSTGRES_USER")
		if user == "" {
			if parsed, err := url.Parse(uri); err == nil && parsed.User != nil {
				user = parsed.User.Username()
			}
		}
		if user == "" {
			user = "postgres"
		}
		target := "(POSTGRES_URI ilegible)"
		// Un DSN "host=… password=…" también lo acepta url.Parse (todo en Path):
		// solo se usa si hay host, para no imprimir la contraseña.
		if parsed, err := url.Parse(uri); err == nil && parsed.Host != "" {
			target = parsed.Host + parsed.Path
		}
		return PostgresConfig{ConnStr: uri, User: user, Target: target}
	}

	host := envOrDefault("POSTGRES_HOST", "localhost")
	port := envOrDefault("POSTGRES_PORT", "5432")
	user := envOrDefault("POSTGRES_USER", "edugo")
	password := envOrDefault("POSTGRES_PASSWORD", "edugo123")
	dbname := envOrDefault("POSTGRES_DB", "edugo")
	sslmode := envOrDefault("POSTGRES_SSLMODE", "disable")

	connStr := fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		host, port, user, password, dbname, sslmode,
	)
	return PostgresConfig{ConnStr: connStr, User: user, Target: fmt.Sprintf("%s:%s/%s", host, port, dbname)}
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
